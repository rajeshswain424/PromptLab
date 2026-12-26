# PromptLab: AI engineering notes

My revision notes. Each step I build adds a section here, so these notes always match the code.

| Step | Topic | Status |
|---|---|---|
| 1 | Basic prompt and chat memory | Done |
| 2 | Streaming, and showing the model's thinking | Done |
| 3 | Structured output | Next |

**In a hurry?** Read [Quick revision](#quick-revision) at the end.

---

## Step 1: Basic prompt and chat memory

### What I built

```
React page   -->  Go server         -->  Groq (runs the LLM)
(keeps the        (adds the system       (reads everything,
 conversation)     prompt and key)        writes a reply)
             <--                    <--
```

- [backend/main.go](backend/main.go): the Go server. The main function is `askLLM`.
- [frontend/src/App.jsx](frontend/src/App.jsx): the chat page. The main function is `sendMessage`.

### 1. LLM

An LLM (large language model) is a program that reads text and predicts what text should come next, one small piece at a time. A chat reply is that prediction repeated until the answer is complete.

It can sound sure and still be wrong. This is called **hallucination**.

### 2. Calling an LLM

Calling an LLM is one HTTP POST: send JSON, get JSON back.

```json
{
  "model": "openai/gpt-oss-20b",
  "messages": [{ "role": "user", "content": "What is a token?" }],
  "temperature": 0.7
}
```

The answer is in `choices[0].message.content`. (With streaming this changes, see step 2.)

Many providers use this same format, known as "OpenAI-compatible". Changing provider often means changing only the URL, the key and the model name.

### 3. Prompts and roles

A **prompt** is everything we send to the model. It is a list of messages, and each one has a role that says who is speaking.

| Role | Who writes it | Purpose |
|---|---|---|
| `system` | Me, the developer | Rules: behaviour, tone, format |
| `user` | The person chatting | The question or request |
| `assistant` | The model | Its own earlier replies |

**Why roles are needed:** the model receives the whole conversation as one long text. Roles let it tell my rules, the user's words and its own words apart.

**Remember:** the model gives `system` more weight, but this is not a guarantee. Users can sometimes talk it out of its rules, so never put secrets in a system prompt.

**In the code:** `systemPrompt` in `main.go`.

### 4. Memory: the LLM has none

The model forgets everything after each reply. The word for this is **stateless**. A chat only seems to remember because we send the whole conversation again every time:

```json
[
  { "role": "system",    "content": "You are a friendly tutor..." },
  { "role": "user",      "content": "My name is Raj" },
  { "role": "assistant", "content": "Nice to meet you, Raj!" },
  { "role": "user",      "content": "What is my name?" }
]
```

**Where the conversation is stored:** only in the `messages` list in `App.jsx`. There is no database, so refreshing the page erases it.

**In the code:** `sendMessage` adds the new message to the old ones and sends them all. `askLLM` puts the system prompt on top.

### 5. Tokens

A token is a small piece of text: a word, part of a word, or punctuation. LLMs read and write tokens, and providers charge for them.

- **Sent (prompt) tokens:** everything we send, including the old messages.
- **Received (completion) tokens:** everything the model writes.

The Go terminal prints both. In my first test, sent tokens went from 109 to 172 on the second message, because the history had grown.

**Surprise:** received tokens can be much higher than the reply looks. Our model is a **reasoning model**: it writes hidden thinking before the answer, and those tokens count too. In one test, 45 of the 75 received tokens were thinking.

### 6. Context window

The context window is the most tokens a model can handle at once. For our model it is 131,072. The history and the new reply both have to fit.

When a chat gets too long, apps drop the oldest messages or replace them with a summary. PromptLab does not do this yet.

### 7. Temperature

Temperature controls how random the reply is.

- **0:** most predictable. Good for facts, code and extracting data.
- **Higher, such as 1:** more varied. Good for ideas and stories.

Even at 0, the same question can sometimes get a slightly different answer. PromptLab uses 0.7.

### 8. API key safety

Anyone can read the code of a web page, so a key in React is a public key. That is why the Go server sits in the middle: only Go knows the key.

The key comes from the `GROQ_API_KEY` environment variable. It is never written in the code or saved to git.

### 9. Sending the request in Go

```go
resp, err := httpClient.Do(req)
```

The lines before this only prepare the request. `Do` sends it and waits for the reply to **start**. The reply's body is read after that. Step 2 uses this to read the body piece by piece.

There are two different ways to fail, so the code checks both:

- **`err` is set:** no reply came back, for example no internet or a timeout.
- **`resp.StatusCode` is not 200:** a reply came, but it says there is a problem. 401 means a wrong key, 429 means too many requests.

### Try it yourself

1. **System prompt:** change `systemPrompt` to `"You are a pirate."` and restart the Go server.
2. **Temperature:** set it to `0` and ask the same question twice. Then try `1.5`.
3. **Memory:** in `App.jsx`, send `conversation.slice(-1)` instead of `conversation`. Tell it your name, then ask for it. Change it back afterwards.

---

## Step 2: Streaming

### What changed

| | Step 1 | Step 2 |
|---|---|---|
| Groq sends | One complete reply | Many small pieces |
| Go server | Waits, then passes on the reply | Passes on each piece at once |
| React page | Shows the reply when complete | Adds each piece as it arrives |

The prompt, the roles and the memory work exactly as before.

### 1. Why stream

The model writes its answer token by token anyway. Without streaming, the user waits for the last token before seeing the first.

**Streaming does not make the model faster. It makes the wait feel shorter.**

The number to watch is **time to first token (TTFT)**: how long until the first text appears. The Go terminal prints it for every message. In one test, a 250-word answer started after 0.52s and finished after 0.87s. Groq is very fast, so the gap is small here. With slower models it can be many seconds.

### 2. Chunks and delta

With `"stream": true`, Groq sends many small **chunks** instead of one reply. Each chunk has a **delta**, which means "what is new since the last chunk". It is often just one word.

- Step 1: `choices[0].message.content` is the whole answer.
- Step 2: `choices[0].delta.content` is the next small piece.

Joining all the pieces gives the full answer.

### 3. SSE: the format of the stream

SSE (server-sent events) is a simple text format for sending many small messages over one HTTP response. Each event starts with `data: ` and ends with an empty line:

```
data: {"text": "Hel"}

data: {"text": "lo!"}

data: {"done": true}
```

Groq uses this format to talk to Go, and Go uses it to talk to React. Groq marks the end with `data: [DONE]`.

**In the code:** `askLLM` reads the events from Groq. `sendEvent` writes events to the browser. `readStream` in `App.jsx` reads them.

### 4. Flush

Go normally collects small writes and sends them together, which is good for normal pages but bad for streaming. `Flush` means "send what you have right now".

### 5. The buffer in `readStream`

The network does not care where an event ends. One read can contain two and a half events. So the page keeps the text in a **buffer**, handles the complete events, and saves the unfinished half for the next read.

### 6. Errors in the middle of a stream

The HTTP status (200, 502...) is sent before the first piece of text. If something breaks after that, it is too late to change the status. So:

- **The error is sent as an event:** `{"error": "..."}`.
- **The end is also an event:** `{"done": true}`. If the stream stops without it, we know the answer is incomplete.

### 7. Stopping early

If the user closes the page during a reply, Go notices and closes its request to Groq too. This works because we pass `r.Context()` to the request. The context is Go's way of saying "nobody needs this any more".

### 8. Reasoning: the model thinks before it answers

Our model is a **reasoning model**: it writes notes to itself first, then the answer. This helps with maths, logic and code.

One real reply, to "A shirt costs 800 rupees after a 20% discount. What was the original price?":

| Time | What happened |
|---|---|
| 0 to 690 ms | Request travels to Groq, waits its turn, and the model reads the prompt |
| 694 ms | First piece of thinking |
| 743 ms | First piece of the answer |
| 744 ms | `[DONE]` |

It wrote about 68 tokens of thinking for a 6-word answer:

> We need to solve: final price after 20% discount = 800 rupees. That means 800 is 80% of original price...

The two kinds of text arrive in different fields: `delta.reasoning` is the thinking, and `delta.content` is the answer. Thinking tokens cost money too. The Go terminal prints them as `thinking=`.

### 9. Showing the thinking in the chat

1. **Go** reads both fields and sends two kinds of event: `{"thinking": "..."}` and `{"text": "..."}`.
2. **React** keeps them apart: `thinking` goes in the box, `content` goes in the message bubble.
3. **The `Thinking` component** is open while the model thinks. It closes to "Thought for 0.4s" when the answer starts. Click it to open it again.

**We do not send old thinking back to the model.** Only `role` and `content` are sent, which saves tokens.

**Raw thinking and summaries:** we show the raw thinking. Many chat apps show short lines instead, such as "Planning advice on improving English writing". Those are usually a summary of the raw thinking, made in an extra step.

**Be careful in a real product:** raw thinking can repeat the system prompt. In my test it quoted the whole prompt, word for word. It can also contain wrong ideas that the model later drops.

### 10. Reasoning effort

`reasoning_effort` controls how much the model thinks. The same question at each setting, one run each:

| Setting | Thinking tokens | First piece of the answer |
|---|---|---|
| `low` | 6 | 0.46s |
| `medium` (ours) | 55 | 0.52s |
| `high` | 559 | 0.88s |

Use more for hard problems and less for simple chat. More thinking means a slower and more expensive reply.

### Good to know

- **If you stop the Go server during a reply**, the page can keep waiting. Refresh it. This comes from Vite's development proxy, not from streaming itself.

### Try it yourself

1. **See it clearly:** ask for a long answer, such as "Write a 500-word story".
2. **See the pieces:** add `fmt.Printf("%q ", piece)` inside the function that `chatHandler` gives to `askLLM`, then restart the Go server and watch the terminal.
3. **Break it:** remove the `Flush` line in `sendEvent`. The reply appears in big jumps. Put it back afterwards.
4. **Make it think more:** change `ReasoningEffort` to `"high"`, restart the Go server, and compare the thinking box and the `thinking=` number.

---

## Quick revision

Try to answer each question before you open it.

### Step 1

<details>
<summary>Why does the chat remember what I said earlier?</summary>

The whole conversation is sent again with every message. The model itself remembers nothing.
</details>

<details>
<summary>What are the three roles, and who writes each one?</summary>

`system` is written by the developer, `user` by the person chatting, and `assistant` by the model.
</details>

<details>
<summary>Why do long chats cost more?</summary>

Every old message is sent again each time, so the sent tokens keep growing.
</details>

<details>
<summary>What happens when a chat gets bigger than the context window?</summary>

It no longer fits, so the app has to drop or summarize old messages.
</details>

<details>
<summary>Which temperature suits extracting data from text?</summary>

0 or close to it, because you want the most predictable answer.
</details>

<details>
<summary>Why not call Groq straight from React?</summary>

The API key would be visible to anyone who opens the page.
</details>

<details>
<summary>Is a wrong API key an <code>err</code> from <code>Do</code>?</summary>

No. Groq did reply, with status 401, so it shows up in `resp.StatusCode`.
</details>

### Step 2

<details>
<summary>Does streaming make the model faster?</summary>

No. The total time is the same, but the user sees the first words much sooner.
</details>

<details>
<summary>What is TTFT?</summary>

Time to first token: how long until the first piece of the reply appears.
</details>

<details>
<summary>What is the difference between <code>message</code> and <code>delta</code>?</summary>

`message` holds the whole reply. `delta` holds only the new piece since the last chunk.
</details>

<details>
<summary>Why does the page need a buffer?</summary>

The network can cut an event in half. The buffer keeps the unfinished half until the rest arrives.
</details>

<details>
<summary>Why is an error sent as an event and not as a status code?</summary>

The status is sent before the first piece of text, so it cannot be changed later.
</details>

<details>
<summary>How do we know a streamed reply is complete?</summary>

The stream ends with a special event: `[DONE]` from Groq, and `{"done": true}` from our Go server.
</details>

<details>
<summary>What is the difference between <code>delta.reasoning</code> and <code>delta.content</code>?</summary>

`reasoning` is the model's notes to itself. `content` is the answer for the user. The thinking always comes first.
</details>

<details>
<summary>Why do many apps hide the raw thinking?</summary>

It can reveal the system prompt, and it can contain ideas that the model later drops.
</details>

<details>
<summary>What does <code>reasoning_effort</code> change?</summary>

How much the model thinks. Higher can give better answers to hard questions, but it is slower and uses more tokens.
</details>
