import { useState } from "react";
import { FolderOpen } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Field, FieldDescription, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import { WorkbenchService } from "@/lib/api";
import { errorText, useWorkbench } from "@/lib/store";

export function AddProjectDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const refresh = useWorkbench((s) => s.refreshProjects);
  const [repo, setRepo] = useState("");
  const [ref, setRef] = useState("");
  const [busy, setBusy] = useState(false);

  const done = async (name: string) => {
    await refresh();
    toast.success(`Added ${name}`);
    setRepo("");
    setRef("");
    onOpenChange(false);
  };

  const addRepo = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const p = await WorkbenchService.AddRepo(repo, ref.trim());
      await done(p.repo);
    } catch (err) {
      toast.error(errorText(err));
    } finally {
      setBusy(false);
    }
  };

  const addFolder = async () => {
    setBusy(true);
    try {
      const p = await WorkbenchService.AddFolder();
      if (p.id) await done(p.repo);
    } catch (err) {
      toast.error(errorText(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Add a project</DialogTitle>
          <DialogDescription>Each session clones the repository into its own sandbox.</DialogDescription>
        </DialogHeader>
        <form onSubmit={addRepo}>
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="repo">GitHub repository</FieldLabel>
              <Input id="repo" autoFocus placeholder="owner/name" value={repo} onChange={(e) => setRepo(e.target.value)} className="font-mono" spellCheck={false} />
            </Field>
            <Field>
              <FieldLabel htmlFor="ref">Branch, tag or commit</FieldLabel>
              <Input id="ref" placeholder="Default branch" value={ref} onChange={(e) => setRef(e.target.value)} className="font-mono" spellCheck={false} />
            </Field>
          </FieldGroup>
          <DialogFooter className="mt-6">
            <Button type="submit" disabled={busy || !repo.trim()}>
              Add repository
            </Button>
          </DialogFooter>
        </form>
        <div className="flex items-center gap-3 text-muted-foreground text-xs">
          <Separator className="flex-1" />
          or
          <Separator className="flex-1" />
        </div>
        <Field>
          <Button variant="outline" onClick={addFolder} disabled={busy}>
            <FolderOpen />
            Choose a local checkout
          </Button>
          <FieldDescription>Its origin and branch are cloned, and you can apply a session's changes back to it.</FieldDescription>
        </Field>
      </DialogContent>
    </Dialog>
  );
}
