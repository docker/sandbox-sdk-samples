// Secrets manages the account's stored secrets. Values go in and never come
// back: the API does not return them, and neither does this page.
import { useEffect, useState } from "react";
import { KeyRound, RefreshCw, Star, Trash2 } from "lucide-react";
import { SecretService, SecretView, errorMessage } from "../api";
import { attempt, dialogs, useStore } from "../store";
import { Button, Spinner, timeAgo } from "./ui";

export function Secrets() {
  const [secrets, setSecrets] = useState<SecretView[] | null>(null);
  const [error, setError] = useState("");
  const [form, setForm] = useState({ service: "", token: "", name: "" });
  const toast = useStore((s) => s.toast);

  const load = async () => {
    try {
      setSecrets(await SecretService.List());
      setError("");
    } catch (e) {
      setError(errorMessage(e));
      setSecrets([]);
    }
  };
  useEffect(() => void load(), []);

  const save = async () => {
    const { service, token, name } = form;
    try {
      if (name.trim()) await SecretService.CreateNamed(name.trim(), service.trim(), token);
      else await SecretService.SetDefault(service.trim(), token);
      toast("ok", name ? `Secret ${name} created` : `Default secret for ${service} saved`);
      setForm({ service: "", token: "", name: "" });
      void load();
    } catch (e) {
      toast("error", errorMessage(e));
    }
  };

  const remove = async (s: SecretView) => {
    if (await dialogs.confirm(`Delete ${s.name}?`, "Sandboxes created afterwards will not get this secret.", true)) {
      if (await attempt(() => SecretService.Delete(s.id), `${s.name} deleted`)) void load();
    }
  };

  return (
    <div className="page">
      <header className="sandbox-head">
        <div>
          <h1>Secrets</h1>
          <div className="muted small">Credentials kits ask for are bound automatically to the default secret of their service.</div>
        </div>
        <Button icon={<RefreshCw size={13} />} onClick={load}>
          Refresh
        </Button>
      </header>
      <div className="secrets">
        <div className="card secrets-form">
          <div className="card-title">
            <KeyRound size={14} /> Add a token
          </div>
          <label className="field">
            <span>Service</span>
            <input placeholder="github, anthropic, mistral…" value={form.service} onChange={(e) => setForm({ ...form, service: e.target.value })} />
          </label>
          <label className="field">
            <span>Token</span>
            <input type="password" placeholder="never shown again" value={form.token} onChange={(e) => setForm({ ...form, token: e.target.value })} />
          </label>
          <label className="field">
            <span>Name (empty: the service's default)</span>
            <input placeholder="docker-sbx:<service>" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
          </label>
          <Button variant="primary" onClick={save} disabled={!form.service.trim() || !form.token}>
            Save secret
          </Button>
        </div>
        <div className="card secrets-list">
          {secrets === null && <Spinner />}
          {error && <div className="error-box">{error}</div>}
          {secrets?.length === 0 && !error && <div className="muted">No secrets yet.</div>}
          {!!secrets?.length && (
            <table className="table">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Service</th>
                  <th>Type</th>
                  <th>Owner</th>
                  <th>Updated</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {secrets.map((s) => (
                  <tr key={s.id}>
                    <td>
                      {s.default && <Star size={12} className="warn" />} {s.name}
                    </td>
                    <td>{s.service || "—"}</td>
                    <td className="muted">{s.type}</td>
                    <td className="muted mono small">{s.sandbox_id || "account"}</td>
                    <td className="muted">{timeAgo(s.updated_at)}</td>
                    <td>
                      {!s.sandbox_id && (
                        <button className="icon-btn" title="Delete" onClick={() => remove(s)}>
                          <Trash2 size={13} />
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </div>
    </div>
  );
}
