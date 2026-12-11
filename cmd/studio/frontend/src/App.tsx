import { useEffect } from "react";
import { Boxes, Unplug } from "lucide-react";
import { SandboxService } from "./api";
import { adoptTerminals, attempt, connectEvents, loadBackend, useStore } from "./store";
import { CreateDialog } from "./components/CreateDialog";
import { SandboxView } from "./components/SandboxView";
import { Secrets } from "./components/Secrets";
import { Sidebar } from "./components/Sidebar";
import { Button, Dialogs, Empty, Toasts } from "./components/ui";

export default function App() {
  const { page, creating, setCreating } = useStore();
  const box = useStore((s) => s.sandboxes.find((b) => b.id === s.selected));
  const sandboxes = useStore((s) => s.sandboxes);
  const backend = useStore((s) => s.backend);
  const useBackend = useStore((s) => s.useBackend);
  const other = backend?.target === "local" ? "cloud" : "local";

  useEffect(() => {
    const off = connectEvents();
    void attempt(loadBackend);
    void attempt(adoptTerminals);
    // The watcher pushes changes; this read fills the list at once. Its
    // failure is the backend's, which the sidebar already explains.
    SandboxService.List()
      .then((list) => useStore.setState({ sandboxes: list ?? [], loaded: true }))
      .catch(() => {});
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key === "n") {
        e.preventDefault();
        setCreating(true);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => {
      off();
      window.removeEventListener("keydown", onKey);
    };
  }, [setCreating]);

  return (
    <div className="app">
      <div className="titlebar-drag" />
      <Sidebar />
      <main className="main">
        {page === "secrets" ? (
          <Secrets />
        ) : box ? (
          <SandboxView box={box} />
        ) : backend?.error ? (
          <Empty icon={<Unplug size={36} />} title={backend.target === "local" ? "The local daemon is not reachable" : "Docker Cloud is not reachable"}>
            <p className="muted">{backend.error}</p>
            <Button variant="primary" onClick={() => useBackend(other)}>
              Use {other === "local" ? "the local daemon" : "Docker Cloud"} instead
            </Button>
          </Empty>
        ) : (
          <Empty icon={<Boxes size={36} />} title={sandboxes.length ? "Select a sandbox" : "No sandboxes yet"}>
            <p className="muted">Each sandbox is a disposable Linux microVM: terminals, files, processes and an AI agent, all inside.</p>
            <Button variant="primary" onClick={() => setCreating(true)}>
              Create a sandbox
            </Button>
          </Empty>
        )}
      </main>
      {creating && <CreateDialog />}
      <Dialogs />
      <Toasts />
    </div>
  );
}
