// Agent is a chat with Claude working inside the sandbox. The conversation
// lives in the store and keeps updating while you look at other tabs.
import { useEffect, useMemo, useRef, useState } from "react";
import { marked } from "marked";
import DOMPurify from "dompurify";
import { Bot, ChevronRight, RotateCcw, Send, Square, Terminal, FileText, PencilLine, User } from "lucide-react";
import { AgentService } from "../api";
import { AgentItem, useStore } from "../store";
import { Button, Empty, Spinner } from "./ui";

const suggestions = [
  "What is installed in this sandbox? Summarize the OS, languages and tools.",
  "Write a small Flask app with a /health endpoint, start it in the background on port 8000 and prove it answers.",
  "Clone https://github.com/octocat/Hello-World and explain what is in it.",
];

export function Agent({ sandboxId, running }: { sandboxId: string; running: boolean }) {
  const conv = useStore((s) => s.conversations[sandboxId]) ?? { items: [], busy: false };
  const { ask, resetAgent } = useStore.getState();
  const [prompt, setPrompt] = useState("");
  const [available, setAvailable] = useState<boolean | null>(null);
  const bottom = useRef<HTMLDivElement>(null);

  useEffect(() => void AgentService.Available().then(setAvailable), []);
  useEffect(() => bottom.current?.scrollIntoView({ behavior: "smooth" }), [conv.items.length, conv.busy]);

  const submit = (text = prompt) => {
    if (!text.trim() || conv.busy) return;
    setPrompt("");
    void ask(sandboxId, text.trim());
  };

  if (available === false) {
    return (
      <Empty icon={<Bot size={28} />} title="The agent needs an Anthropic API key">
        <p className="muted">
          Start Sandbox Studio with <code>ANTHROPIC_API_KEY</code> set.
        </p>
      </Empty>
    );
  }
  if (!running) return <Empty icon={<Bot size={28} />} title="The sandbox is not running" />;

  return (
    <div className="agent">
      <div className="agent-log">
        {conv.items.length === 0 && (
          <div className="agent-intro">
            <Bot size={30} />
            <h3>Claude, inside this sandbox</h3>
            <p className="muted">It can run commands and read and write files here, and only here.</p>
            <div className="suggestions">
              {suggestions.map((s) => (
                <button key={s} className="suggestion" onClick={() => submit(s)}>
                  {s}
                </button>
              ))}
            </div>
          </div>
        )}
        {conv.items.map((item, i) => (
          <AgentRow key={i} item={item} />
        ))}
        {conv.busy && (
          <div className="agent-working">
            <Spinner /> working…
          </div>
        )}
        <div ref={bottom} />
      </div>
      <form
        className="agent-input"
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <textarea
          placeholder="Ask Claude to do something in this sandbox…  (⏎ to send, ⇧⏎ for a new line)"
          value={prompt}
          rows={2}
          onChange={(e) => setPrompt(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey) {
              e.preventDefault();
              submit();
            }
          }}
        />
        <div className="agent-buttons">
          {conv.busy ? (
            <Button small variant="danger" icon={<Square size={12} />} onClick={() => AgentService.Cancel(sandboxId)}>
              Stop
            </Button>
          ) : (
            <Button small type="submit" variant="primary" icon={<Send size={12} />} disabled={!prompt.trim()}>
              Send
            </Button>
          )}
          <Button small variant="ghost" icon={<RotateCcw size={12} />} disabled={conv.busy || conv.items.length === 0} onClick={() => resetAgent(sandboxId)}>
            New chat
          </Button>
        </div>
      </form>
    </div>
  );
}

function AgentRow({ item }: { item: AgentItem }) {
  switch (item.kind) {
    case "user":
      return (
        <div className="msg msg-user">
          <User size={14} />
          <div>{item.text}</div>
        </div>
      );
    case "text":
      return <Markdown text={item.text} />;
    case "error":
      return <div className="error-box">{item.text}</div>;
    case "tool":
      return <ToolCall item={item} />;
  }
}

function Markdown({ text }: { text: string }) {
  const html = useMemo(() => DOMPurify.sanitize(marked.parse(text, { async: false })), [text]);
  return <div className="msg msg-assistant markdown" dangerouslySetInnerHTML={{ __html: html }} />;
}

const toolIcons: Record<string, JSX.Element> = {
  bash: <Terminal size={13} />,
  read_file: <FileText size={13} />,
  write_file: <PencilLine size={13} />,
};

function ToolCall({ item }: { item: Extract<AgentItem, { kind: "tool" }> }) {
  const [open, setOpen] = useState(false);
  const pending = item.result === undefined;
  return (
    <div className={`tool${item.isError ? " tool-error" : ""}`}>
      <button className="tool-head" onClick={() => setOpen(!open)}>
        <ChevronRight size={13} className={open ? "rot" : ""} />
        {toolIcons[item.tool] ?? <Terminal size={13} />}
        <span className="tool-name">{item.tool}</span>
        <span className="mono ellipsis">{item.summary.split("\n")[0]}</span>
        {pending && <Spinner size={12} />}
      </button>
      {open && (
        <div className="tool-body">
          {item.summary.includes("\n") && <pre className="tool-input">{item.summary}</pre>}
          <pre>{pending ? "running…" : item.result}</pre>
        </div>
      )}
    </div>
  );
}
