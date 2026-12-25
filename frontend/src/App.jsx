import { useEffect, useRef, useState } from "react";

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

      // If the Go server is not running, the reply is not JSON, so use {} instead.
      const data = await response.json().catch(() => ({}));
      if (!response.ok) {
        throw new Error(data.error || "Could not reach the Go server. Is it running on port 8081?");
      }

      // Add the model's reply to the conversation.
      setMessages([...conversation, { role: "assistant", content: data.reply }]);
    } catch (err) {
      setError(err.message);
    } finally {
      setLoading(false);
    }
  }

  return (
    <div className="chat">
      <h1>PromptLab</h1>

      <div className="messages">
        {messages.length === 0 && <p className="hint">Ask me anything to start.</p>}

        {messages.map((message, index) => (
          <div key={index} className={"message " + message.role}>
            {message.content}
          </div>
        ))}

        {loading && <p className="hint">Thinking...</p>}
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
