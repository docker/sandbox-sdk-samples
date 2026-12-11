// Files browses a sandbox's filesystem, edits text files with CodeMirror,
// and moves files to and from this machine through native dialogs.
import { useCallback, useEffect, useMemo, useState } from "react";
import CodeMirror from "@uiw/react-codemirror";
import { oneDark } from "@codemirror/theme-one-dark";
import { LanguageDescription, LanguageSupport } from "@codemirror/language";
import { languages } from "@codemirror/language-data";
import { keymap } from "@codemirror/view";
import {
  ArrowUp,
  Download,
  File,
  FilePlus,
  Folder,
  FolderPlus,
  FolderUp,
  Link2,
  RefreshCw,
  Save,
  Trash2,
  Upload,
} from "lucide-react";
import { Entry, FileService, errorMessage } from "../api";
import { attempt, dialogs, useStore } from "../store";
import { Button, Empty, Spinner, formatBytes } from "./ui";

const HOME = "/home/agent/workspace";

const join = (dir: string, name: string) => (dir === "/" ? `/${name}` : `${dir}/${name}`);
const parent = (dir: string) => dir.replace(/\/[^/]+\/?$/, "") || "/";

interface OpenFile {
  path: string;
  content: string;
  saved: string;
  binary: boolean;
}

export function Files({ sandboxId }: { sandboxId: string }) {
  const [dir, setDir] = useState(HOME);
  const [pathInput, setPathInput] = useState(HOME);
  const [entries, setEntries] = useState<Entry[] | null>(null);
  const [error, setError] = useState("");
  const [file, setFile] = useState<OpenFile | null>(null);
  const toast = useStore((s) => s.toast);

  const load = useCallback(
    async (d: string) => {
      setError("");
      try {
        setEntries(await FileService.List(sandboxId, d));
        setDir(d);
        setPathInput(d);
      } catch (e) {
        setError(errorMessage(e));
        setEntries([]);
      }
    },
    [sandboxId],
  );
  useEffect(() => void load(HOME), [load]);

  const open = async (path: string) => {
    if (file && file.content !== file.saved && !(await dialogs.confirm("Discard changes?", `${file.path} has unsaved changes.`))) return;
    try {
      const fc = await FileService.Read(sandboxId, path);
      setFile({ path, content: fc.content, saved: fc.content, binary: fc.binary });
    } catch (e) {
      toast("error", errorMessage(e));
    }
  };

  const save = async () => {
    if (!file) return;
    const content = file.content;
    if (await attempt(() => FileService.Write(sandboxId, file.path, content), `Saved ${file.path}`)) {
      setFile((f) => (f ? { ...f, saved: content } : f));
      void load(dir);
    }
  };

  const newFile = async () => {
    const name = await dialogs.prompt("New file", "File name", "untitled.txt");
    if (!name) return;
    const path = join(dir, name);
    if (await attempt(() => FileService.Write(sandboxId, path, ""))) {
      await load(dir);
      setFile({ path, content: "", saved: "", binary: false });
    }
  };

  const newFolder = async () => {
    const name = await dialogs.prompt("New folder", "Folder name");
    if (name && (await attempt(() => FileService.Mkdir(sandboxId, join(dir, name))))) void load(dir);
  };

  const remove = async (e: Entry) => {
    const path = join(dir, e.name);
    if (!(await dialogs.confirm(`Delete ${e.name}?`, `${path} will be removed${e.dir ? " with everything in it" : ""}.`, true))) return;
    if (await attempt(() => FileService.Remove(sandboxId, path), `Deleted ${e.name}`)) {
      if (file?.path.startsWith(path)) setFile(null);
      void load(dir);
    }
  };

  const upload = async (folder: boolean) => {
    try {
      const done = folder ? await FileService.UploadFolder(sandboxId, dir) : await FileService.Upload(sandboxId, dir);
      if (done) {
        toast("ok", folder ? "Folder uploaded" : `${done} item(s) uploaded`);
        void load(dir);
      }
    } catch (e) {
      toast("error", errorMessage(e));
    }
  };

  const download = async (e: Entry) => {
    try {
      const local = await FileService.Download(sandboxId, join(dir, e.name), e.dir);
      if (local) toast("ok", `Saved to ${local}`);
    } catch (err) {
      toast("error", errorMessage(err));
    }
  };

  return (
    <div className="files">
      <div className="files-browser">
        <div className="toolbar">
          <button className="icon-btn" title="Up" onClick={() => load(parent(dir))} disabled={dir === "/"}>
            <ArrowUp size={15} />
          </button>
          <form
            className="path-form"
            onSubmit={(e) => {
              e.preventDefault();
              void load(pathInput.trim() || "/");
            }}
          >
            <input className="path-input" value={pathInput} onChange={(e) => setPathInput(e.target.value)} spellCheck={false} />
          </form>
          <button className="icon-btn" title="Refresh" onClick={() => load(dir)}>
            <RefreshCw size={14} />
          </button>
        </div>
        <div className="toolbar toolbar-actions">
          <button className="icon-btn" title="New file" onClick={newFile}>
            <FilePlus size={15} />
          </button>
          <button className="icon-btn" title="New folder" onClick={newFolder}>
            <FolderPlus size={15} />
          </button>
          <button className="icon-btn" title="Upload files" onClick={() => upload(false)}>
            <Upload size={15} />
          </button>
          <button className="icon-btn" title="Upload a folder" onClick={() => upload(true)}>
            <FolderUp size={15} />
          </button>
        </div>
        <div className="file-list">
          {entries === null && (
            <div className="center">
              <Spinner />
            </div>
          )}
          {error && <div className="error-box">{error}</div>}
          {entries?.length === 0 && !error && <div className="muted pad">Empty directory</div>}
          {entries?.map((e) => {
            const path = join(dir, e.name);
            return (
              <div
                key={e.name}
                className={`file-row${file?.path === path ? " active" : ""}`}
                onClick={() => (e.dir ? load(path) : open(path))}
              >
                {e.dir ? <Folder size={15} className="folder" /> : e.link ? <Link2 size={15} /> : <File size={15} />}
                <span className="file-name">{e.name}</span>
                <span className="file-meta">{e.dir ? "" : formatBytes(e.size)}</span>
                <span className="file-actions">
                  <button className="icon-btn" title="Download" onClick={(ev) => (ev.stopPropagation(), download(e))}>
                    <Download size={13} />
                  </button>
                  <button className="icon-btn" title="Delete" onClick={(ev) => (ev.stopPropagation(), remove(e))}>
                    <Trash2 size={13} />
                  </button>
                </span>
              </div>
            );
          })}
        </div>
      </div>
      <div className="files-editor">
        {file ? <Editor file={file} onChange={(content) => setFile({ ...file, content })} onSave={save} /> : (
          <Empty icon={<File size={28} />} title="No file open">
            <p className="muted">Click a file to edit it. Changes are written straight into the sandbox.</p>
          </Empty>
        )}
      </div>
    </div>
  );
}

function Editor({ file, onChange, onSave }: { file: OpenFile; onChange: (v: string) => void; onSave: () => Promise<void> }) {
  const [lang, setLang] = useState<LanguageSupport | null>(null);
  useEffect(() => {
    setLang(null);
    const desc = LanguageDescription.matchFilename(languages, file.path);
    desc?.load().then(setLang).catch(() => {});
  }, [file.path]);

  const saveKey = useMemo(
    () =>
      keymap.of([
        {
          key: "Mod-s",
          preventDefault: true,
          run: () => {
            void onSave();
            return true;
          },
        },
      ]),
    [onSave],
  );

  const dirty = file.content !== file.saved;
  if (file.binary) {
    return (
      <Empty icon={<File size={28} />} title="Binary file">
        <p className="muted">{file.path} is not text. Download it to open it locally.</p>
      </Empty>
    );
  }
  return (
    <div className="editor">
      <div className="editor-head">
        <span className="mono">{file.path}</span>
        {dirty && <span className="dirty">● unsaved</span>}
        <span className="spacer" />
        <Button small variant="primary" icon={<Save size={13} />} onClick={onSave} disabled={!dirty}>
          Save ⌘S
        </Button>
      </div>
      <CodeMirror
        className="cm"
        value={file.content}
        theme={oneDark}
        height="100%"
        extensions={[saveKey, ...(lang ? [lang] : [])]}
        onChange={onChange}
      />
    </div>
  );
}
