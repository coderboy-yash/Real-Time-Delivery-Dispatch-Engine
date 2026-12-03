import { useState } from "react";

/** A code block with a copy button. */
export function Code(props: { children: string; label?: string }) {
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    await navigator.clipboard.writeText(props.children);
    setCopied(true);
    window.setTimeout(() => setCopied(false), 1500);
  };
  return (
    <div className="relative rounded border border-white/6 bg-[#050505]">
      <div className="flex items-center justify-between border-b border-white/6 px-3 py-1">
        <span className="text-[10px] uppercase tracking-wider text-neutral-500">{props.label ?? "code"}</span>
        <button onClick={copy} className="text-[11px] text-neutral-400 hover:text-neutral-100">
          {copied ? "Copied" : "Copy"}
        </button>
      </div>
      <pre className="overflow-x-auto p-3 font-mono text-[12px] leading-relaxed text-neutral-300">{props.children}</pre>
    </div>
  );
}

/** A secret shown once, with copy button and masked by default. */
export function SecretValue(props: { value: string; reveal?: boolean }) {
  const [shown, setShown] = useState(props.reveal ?? false);
  const [copied, setCopied] = useState(false);
  return (
    <div className="flex items-center gap-2 rounded border border-white/10 bg-black px-2 py-1.5">
      <code className="flex-1 truncate font-mono text-[12px] text-neutral-100">
        {shown ? props.value : props.value.slice(0, 12) + "•".repeat(24)}
      </code>
      <button onClick={() => setShown((s) => !s)} className="text-[11px] text-neutral-400 hover:text-neutral-100">
        {shown ? "Hide" : "Show"}
      </button>
      <button
        onClick={async () => {
          await navigator.clipboard.writeText(props.value);
          setCopied(true);
          window.setTimeout(() => setCopied(false), 1500);
        }}
        className="text-[11px] text-red-300 hover:text-red-200"
      >
        {copied ? "Copied" : "Copy"}
      </button>
    </div>
  );
}
