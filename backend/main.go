// Step 1: the basic prompt.
//
// The whole flow:
//
//	React page  -->  this Go server  -->  Groq (runs the LLM)
//	React page  <--  this Go server  <--  Groq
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
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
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
}

// ---------- What Groq sends back ----------

// The real reply has more fields. We only list the ones we need, and Go ignores the rest.
type groqResponse struct {
	// Choices is a list because the API was designed to allow several answers.
	// We always get one, so we read Choices[0].
	Choices []struct {
		Message Message `json:"message"`
	} `json:"choices"`

	// LLMs read and write "tokens" (small pieces of words), and you pay per token.
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`     // what we sent
		CompletionTokens int `json:"completion_tokens"` // what the model wrote
	} `json:"usage"`
}

// An LLM can be slow, so give up after a minute instead of waiting forever.
var httpClient = &http.Client{Timeout: 60 * time.Second}

// askLLM sends the conversation to Groq and returns the model's reply.
// This is the heart of the project: calling an LLM is just one HTTP POST with JSON.
func askLLM(ctx context.Context, apiKey string, conversation []Message) (string, error) {
	// Put the system prompt first, then the conversation so far.
	messages := []Message{{Role: "system", Content: systemPrompt}}
	messages = append(messages, conversation...)

	// 1. Turn the Go struct into JSON.
	body, err := json.Marshal(groqRequest{
		Model:       model,
		Messages:    messages,
		Temperature: 0.7,
	})
	if err != nil {
		return "", err
	}

	// 2. Build the HTTP request. The API key goes in the Authorization header.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, groqURL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	// 3. Send it and wait for the complete answer. (Step 2 will stream it instead.)
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	// For example 401 = wrong key, 429 = too many requests.
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("groq returned %s", resp.Status)
	}

	// 4. Turn the JSON reply back into a Go struct.
	var result groqResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", err
	}
	if len(result.Choices) == 0 {
		return "", fmt.Errorf("groq returned no answer")
	}

	// Watch this in the terminal: "sent" grows with every message,
	// because we send the whole conversation again each time.
	log.Printf("tokens: sent=%d received=%d", result.Usage.PromptTokens, result.Usage.CompletionTokens)

	return result.Choices[0].Message.Content, nil
}

// chatHandler handles POST /api/chat, which the React page calls.
//
//	receives: {"messages": [{"role": "user", "content": "Hi"}]}
//	returns:  {"reply": "Hello!"}   or   {"error": "..."}
func chatHandler(apiKey string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Messages []Message `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || len(input.Messages) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "please send at least one message"})
			return
		}

		reply, err := askLLM(r.Context(), apiKey, input.Messages)
		if err != nil {
			// Full details go to our terminal, a simple message goes to the browser.
			log.Println("error:", err)
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "The AI request failed. Check the Go terminal."})
			return
		}

		writeJSON(w, http.StatusOK, map[string]string{"reply": reply})
	}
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
