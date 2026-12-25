# PromptLab: AI engineering notes

My revision notes. Each step I build adds a section here, so these notes always match the code.

| Step | Topic | Status |
|---|---|---|
| 1 | Basic prompt and chat memory | Done |
| 2 | Streaming | Next |
| 3 | Structured output | Planned |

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

The answer is in `choices[0].message.content`.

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

The lines before this only prepare the request. `Do` sends it and waits for the reply to start. The reply's body is read later, at `Decode`.

There are two different ways to fail, so the code checks both:

- **`err` is set:** no reply came back, for example no internet or a timeout.
- **`resp.StatusCode` is not 200:** a reply came, but it says there is a problem. 401 means a wrong key, 429 means too many requests.

### Try it yourself

1. **System prompt:** change `systemPrompt` to `"You are a pirate."` and restart the Go server.
2. **Temperature:** set it to `0` and ask the same question twice. Then try `1.5`.
3. **Memory:** in `App.jsx`, send `conversation.slice(-1)` instead of `conversation`. Tell it your name, then ask for it. Change it back afterwards.

---

## Quick revision

Try to answer each question before you open it.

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
