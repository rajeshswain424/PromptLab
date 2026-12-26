import { Fragment, useEffect, useRef, useState } from "react";

export default function App() {
  // The whole conversation: [{ role: "user", content: "Hi" }, { role: "assistant", content: "Hello!" }]
  // It uses the same shape as the LLM API, so we can send it as it is.
  const [messages, setMessages] = useState([]);
  const [input, setInput] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  // Scroll to the newest message whenever something changes.
  const bottomRef = useRef(null);
  useEffect(() => {
    bottomRef.current?.scrollIntoView();
  }, [messages, loading, error]);

  async function sendMessage(event) {
    event.preventDefault(); // stop the browser from reloading the page
    const text = input.trim();
    if (!text || loading) return;

    // IMPORTANT IDEA: an LLM has no memory. It forgets everything after each reply.
    // The chat only "remembers" because we send the full conversation every time.
    // TRY IT: send only the last message below, then ask "what did I just say?"
    const conversation = [...messages, { role: "user", content: text }];

    setMessages(conversation); // show the user's message right away
    setInput("");
    setError("");
    setLoading(true);

    try {
      const response = await fetch("/api/chat", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ messages: conversation }),
      });

      if (!response.ok) {
        // If the Go server is not running, the reply is not JSON, so use {} instead.
        const data = await response.json().catch(() => ({}));
        throw new Error(data.error || "Could not reach the Go server. Is it running on port 8081?");
      }

      // The reply arrives in small pieces. Add each piece to what we have so far and
      // show it again. React redraws the message every time, so it looks like typing.
      //
      // "thinking" is only for us to look at. It is not sent back to the model later:
      // our Go server reads just "role" and "content" from each message.
      let reply = { role: "assistant", thinking: "", content: "" };
      let thinkingStarted;
      await readStream(response, (event) => {
        if (event.thinking) {
          if (!reply.thinking) thinkingStarted = Date.now(); // the first piece of thinking
          reply = { ...reply, thinking: reply.thinking + event.thinking };
        }
        if (event.text) {
          // The first piece of the answer means the model has finished thinking.
          const seconds = reply.seconds ?? (Date.now() - thinkingStarted) / 1000;
          reply = { ...reply, seconds, content: reply.content + event.text };
        }
        setMessages([...conversation, reply]);
      });
    } catch (err) {
      setError(err.message);
    } finally {
      setLoading(false);
    }
  }

  // True from pressing Send until the first piece (thinking or answer) arrives.
  // In this time the request travels to Groq and the model reads our prompt.
  const waiting = loading && messages.at(-1)?.role === "user";

  return (
    <div className="chat">
      <h1>PromptLab</h1>

      <div className="messages">
        {messages.length === 0 && <p className="hint">Ask me anything to start.</p>}

        {messages.map((message, index) => (
          <Fragment key={index}>
            {message.thinking && <Thinking message={message} />}
            {message.content && <div className={"message " + message.role}>{message.content}</div>}
          </Fragment>
        ))}

        {waiting && <p className="hint">Waiting for the model...</p>}
        {error && <p className="error">{error}</p>}
        <div ref={bottomRef} />
      </div>

      <form onSubmit={sendMessage}>
        <input
          value={input}
          onChange={(event) => setInput(event.target.value)}
          placeholder="Type a message"
          aria-label="Message"
          autoFocus
        />
        <button disabled={loading || !input.trim()}>Send</button>
      </form>
    </div>
  );
}

// Thinking shows what the model wrote to itself before it answered.
// <details> is a normal HTML element that opens and closes when you click it.
// It is open while the model thinks, and closes by itself when the answer starts.
function Thinking({ message }) {
  const finished = message.content !== "";
  return (
    <details className="thinking" open={!finished}>
      <summary>{finished ? `Thought for ${message.seconds.toFixed(1)}s` : "Thinking"}</summary>
      {message.thinking}
    </details>
  );
}

// readStream reads the events our Go server sends, and calls onEvent for each one.
// The events look like this, with an empty line after each one:
//
//   data: {"thinking": "The user says hi."}
//
//   data: {"text": "Hel"}
//
//   data: {"text": "lo!"}
//
//   data: {"done": true}
async function readStream(response, onEvent) {
  const reader = response.body.getReader();
  const decoder = new TextDecoder(); // turns the raw bytes into text
  let buffer = "";

  while (true) {
    // Wait for the next bytes from the server. "done" means the connection has closed.
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });

    // The network cuts the data at random places, so we may have received two and a half
    // events. Handle the complete ones and keep the unfinished rest for the next round.
    const events = buffer.split("\n\n");
    buffer = events.pop();

    for (const event of events) {
      const data = JSON.parse(event.replace("data: ", ""));
      if (data.error) throw new Error(data.error);
      if (data.done) return; // the reply is complete
      onEvent(data);
    }
  }

  // The connection closed without a "done" event, so part of the reply is missing.
  throw new Error("The connection was lost before the reply was finished.");
}
