import { cn } from "@/lib/utils";
import type { State } from "@/lib/api";
import { statusTone } from "@/lib/format";

/** A small dot that says what a session is doing; the label next to it carries the meaning. */
export function StatusDot({ state, className }: { state: State; className?: string }) {
  const tone = statusTone(state);
  return (
    <span
      aria-hidden
      className={cn(
        "inline-block size-1.5 shrink-0 rounded-full",
        tone === "busy" && "bg-warning",
        tone === "ok" && "bg-success",
        tone === "bad" && "bg-destructive",
        tone === "idle" && "bg-muted-foreground/50",
        className,
      )}
    />
  );
}
