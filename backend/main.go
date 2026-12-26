// Step 2: streaming.
//
// The whole flow:
//
//	React page  -->  this Go server  -->  Groq (runs the LLM)
//	React page  <--  this Go server  <--  Groq
//
// In step 1 the answer came back in one piece, after the model had finished.
// Now each small piece is passed on as soon as the model writes it.
//
// Why not call Groq straight from React? Everything in a web page is visible to
// whoever opens it, including an API key. So the key stays here, on the server.
//
// Run it (PowerShell, from this folder):
//
//	$env:GROQ_API_KEY = "your-key"
//	go run .
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	groqURL = "https://api.groq.com/openai/v1/chat/completions"

	// The LLM we talk to. Groq hosts several; this one is small and fast.
	model = "openai/gpt-oss-20b"

	// 127.0.0.1 means only this computer can reach the server.
	addr = "127.0.0.1:8081"

	// The system prompt tells the model how to behave. The user never sees it.
	// TRY IT: change this to "You are a pirate." and restart the server.
	systemPrompt = "You are a friendly tutor. Keep answers short and simple. " +
		"Write plain text only: no Markdown, no tables."
)

// Message is one line of the conversation. Every chat LLM uses this same shape.
//
// Role says who is speaking:
//
//	"system"    - our instructions to the model
//	"user"      - the person typing
//	"assistant" - the model's earlier replies
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ---------- What we send to Groq ----------

type groqRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`

	// Temperature controls randomness. 0 = most predictable, higher = more varied.
	Temperature float64 `json:"temperature"`

	// ReasoningEffort is how much the model thinks before it answers: "low", "medium" or "high".
	// More thinking helps with hard questions, but it is slower and uses more tokens.
	ReasoningEffort string `json:"reasoning_effort"`

	// Stream asks Groq to send the reply in small pieces instead of all at once.
	Stream bool `json:"stream"`

	// We also ask for the token counts, which arrive at the end of the stream.
	StreamOptions map[string]bool `json:"stream_options"`
}

// ---------- What Groq sends back ----------

// groqChunk is one small piece of the reply. A single answer is made of many chunks.
// The real chunk has more fields. We only list the ones we need, and Go ignores the rest.
type groqChunk struct {
	Choices []struct {
		// In step 1 this was "message", the whole reply.
		// "Delta" means "what is new since the last chunk", often just one word.
		//
		// A chunk holds a piece of the model's thinking OR a piece of the answer.
		// The thinking always comes first.
		Delta struct {
			Reasoning string `json:"reasoning"` // the model's notes to itself
			Content   string `json:"content"`   // the answer
		} `json:"delta"`
	} `json:"choices"`

	Usage tokenUsage `json:"usage"`
}

// LLMs read and write "tokens" (small pieces of words), and you pay per token.
type tokenUsage struct {
	PromptTokens     int `json:"prompt_tokens"`     // what we sent
	CompletionTokens int `json:"completion_tokens"` // what the model wrote, thinking included

	Details struct {
		ReasoningTokens int `json:"reasoning_tokens"` // only the thinking
	} `json:"completion_tokens_details"`
}

// An LLM can be slow, so give up after a minute instead of waiting forever.
var httpClient = &http.Client{Timeout: 60 * time.Second}

// askLLM sends the conversation to Groq and calls onPiece for every piece of the reply.
// This is the heart of the project: calling an LLM is just one HTTP POST with JSON.
//
// onPiece is a function given to us by the caller. askLLM only knows how to talk to Groq,
// and the caller decides what to do with each piece. kind is "thinking" or "text".
func askLLM(ctx context.Context, apiKey string, conversation []Message, onPiece func(kind, piece string)) error {
	start := time.Now()

	// Put the system prompt first, then the conversation so far.
	messages := []Message{{Role: "system", Content: systemPrompt}}
	messages = append(messages, conversation...)

	// 1. Turn the Go struct into JSON.
	body, err := json.Marshal(groqRequest{
		Model:       model,
		Messages:    messages,
		Temperature: 0.7,

		// TRY IT: change this to "high", restart, and compare the thinking and the token count.
		ReasoningEffort: "medium",

		Stream:        true,
		StreamOptions: map[string]bool{"include_usage": true},
	})
	if err != nil {
		return err
	}

	// 2. Build the HTTP request. The API key goes in the Authorization header.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, groqURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	// 3. Send it. Do returns as soon as the reply STARTS, not when it is complete.
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// For example 401 = wrong key, 429 = too many requests.
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("groq returned %s", resp.Status)
	}

	// 4. Read the reply line by line, while the model is still writing it.
	// Scan waits until the next line arrives. The lines look like this:
	//
	//	data: {"choices":[{"delta":{"content":"Hel"}}]}
	//
	//	data: {"choices":[{"delta":{"content":"lo"}}]}
	//
	//	data: [DONE]
	//
	// This format is called SSE (server-sent events).
	var usage tokenUsage
	var firstText time.Duration
	lines := bufio.NewScanner(resp.Body)
	for lines.Scan() {
		data, found := strings.CutPrefix(lines.Text(), "data: ")
		if !found {
			continue // the empty lines between events
		}

		if data == "[DONE]" {
			// "first text" is how long the user looks at an empty screen. Streaming makes this
			// short. It does not make the total any faster.
			log.Printf("tokens: sent=%d received=%d (thinking=%d) | first text after %.2fs, finished after %.2fs",
				usage.PromptTokens, usage.CompletionTokens, usage.Details.ReasoningTokens,
				firstText.Seconds(), time.Since(start).Seconds())
			return nil
		}

		var chunk groqChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return err
		}
		if chunk.Usage.PromptTokens > 0 {
			usage = chunk.Usage
		}

		// The last chunk has only the token counts and no choices.
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta

		if delta.Reasoning != "" {
			onPiece("thinking", delta.Reasoning)
		}
		if delta.Content != "" {
			if firstText == 0 {
				firstText = time.Since(start)
			}
			onPiece("text", delta.Content)
		}
	}
	if err := lines.Err(); err != nil {
		return err
	}

	// We only get here if the lines stopped without [DONE], so the answer is incomplete.
	return errors.New("groq stopped before the reply was finished")
}

// chatHandler handles POST /api/chat, which the React page calls.
//
//	receives: {"messages": [{"role": "user", "content": "Hi"}]}
//	returns:  a stream of events, in the same format Groq uses:
//
//	data: {"thinking": "The user says hi."}
//	data: {"text": "Hel"}
//	data: {"text": "lo!"}
//	data: {"done": true}      or, if something went wrong:  data: {"error": "..."}
func chatHandler(apiKey string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Messages []Message `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || len(input.Messages) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "please send at least one message"})
			return
		}

		// Tell the browser that a stream of events is coming, not one JSON object.
		w.Header().Set("Content-Type", "text/event-stream")

		// Pass every piece to the browser the moment we get it from Groq.
		// This sends {"thinking": "..."} or {"text": "..."}, so React can tell them apart.
		err := askLLM(r.Context(), apiKey, input.Messages, func(kind, piece string) {
			sendEvent(w, map[string]any{kind: piece})
		})
		if err != nil {
			// Full details go to our terminal, a simple message goes to the browser.
			// We cannot use a status code like 502 here: the status is sent before the first
			// piece of text, so it may already be gone. The error has to be an event too.
			log.Println("error:", err)
			sendEvent(w, map[string]any{"error": "The AI request failed. Check the Go terminal."})
			return
		}

		sendEvent(w, map[string]any{"done": true})
	}
}

// sendEvent sends one event of the stream to the browser.
func sendEvent(w http.ResponseWriter, value any) {
	data, _ := json.Marshal(value)
	fmt.Fprintf(w, "data: %s\n\n", data) // the empty line marks the end of the event

	// Go normally collects small writes and sends them together later, which would
	// ruin the streaming. Flush means "send what you have right now".
	// TRY IT: remove this line and the reply appears in big jumps.
	http.NewResponseController(w).Flush()
}

// writeJSON sends any value to the browser as JSON.
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}

func main() {
	// Read the key from the environment so it never ends up in the code or in git.
	apiKey := os.Getenv("GROQ_API_KEY")
	if apiKey == "" {
		log.Fatal("GROQ_API_KEY is not set")
	}

	http.HandleFunc("POST /api/chat", chatHandler(apiKey))

	log.Println("Go server running on http://" + addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}
