// Who may open aefin and what they may do: viewers read, editors correct
// lines and import, administrators also confirm, close months and change
// setup. People are named by a GitHub login or an email. The pure policy
// logic is the platform's own (@kit-src/access).

import { useEffect, useState } from "react";

import { EmptyState, ErrorState, IconButton, Modal, Skeleton, useToast, useUnsavedChanges } from "@kit";
import { addIdentity, normalizePolicy, removeUser, rowProblems, setUserRole, userRoles, type Policy, type PolicyProblem } from "@kit-src/access";

import { api, ApiError, errorText } from "../../api";
import { useFin } from "../../store";
import { SectionHead } from "./common";

const ROLES = [
  { value: "viewer", label: "Viewer: reads everything" },
  { value: "editor", label: "Editor: corrects lines, imports statements" },
  { value: "admin", label: "Administrator: confirms, closes months, sets up" },
];

/** roleOf: the strongest role a person has in the policy. */
export function roleOf(p: Policy, id: string): string {
  const r = userRoles(p, id);
  return r.includes("admin") ? "admin" : r.includes("editor") ? "editor" : r.includes("viewer") ? "viewer" : (r[0] ?? "");
}

export function AccessSection() {
  const { canAdmin } = useFin();
  const [saved, setSaved] = useState<Policy | null>(null);
  const [error, setError] = useState<unknown>(null);
  const load = () => {
    setError(null);
    api
      .policy()
      .then((p) => setSaved(normalizePolicy(p as Policy)))
      .catch(setError);
  };
  useEffect(load, []);
  if (!canAdmin) return <EmptyState icon="lock" text="Only administrators see who has access." />;
  if (error) return <ErrorState text={errorText(error)} onRetry={load} />;
  if (!saved) return <Skeleton shape="row" count={5} />;
  return <PolicyEditor key={JSON.stringify(saved)} saved={saved} onSaved={setSaved} />;
}

function PolicyEditor({ saved, onSaved }: { saved: Policy; onSaved: (p: Policy) => void }) {
  const { access } = useFin();
  const { toast } = useToast();
  const [p, setP] = useState<Policy>(saved);
  const [problems, setProblems] = useState<PolicyProblem[]>([]);
  const [confirm, setConfirm] = useState<string | null>(null);
  const [adding, setAdding] = useState("");
  const [addRole, setAddRole] = useState("viewer");
  const dirty = JSON.stringify(p) !== JSON.stringify(saved);
  const save = async (confirmed = false): Promise<boolean> => {
    try {
      await api.savePolicy(p, confirmed);
      setProblems([]);
      setConfirm(null);
      toast({ text: "Access saved" });
      onSaved(p);
      return true;
    } catch (e) {
      if (e instanceof ApiError && e.status === 409 && e.code === "confirmAccessLoss") {
        setConfirm(e.detail || "This change takes away access from someone who has it now.");
        return false;
      }
      if (e instanceof ApiError && e.problems.length) setProblems(e.problems.map((x) => ({ path: x.path, detail: x.detail })));
      toast({ text: `Access was not saved. ${errorText(e)}`, tone: "error" });
      return false;
    }
  };
  useUnsavedChanges(dirty, { label: "the access list", save: () => save(), discard: () => setP(saved) });
  const add = () => {
    try {
      const id = adding.trim().toLowerCase().replace(/^github:/, "");
      if (!id) return;
      const user = addIdentity({}, id);
      setP((x) => setUserRole({ ...x, users: { ...x.users, [id]: { ...(x.users[id] ?? {}), ...user } } }, id, addRole));
      setAdding("");
    } catch (e) {
      toast({ text: (e as Error).message, tone: "error" });
    }
  };
  const ids = Object.keys(p.users).sort();
  return (
    <>
      <SectionHead title="Access">
        <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" disabled={!dirty} onClick={() => setP(saved)}>
          Discard
        </button>
        <button type="button" className="ui-btn ui-btn-small ui-btn-primary" disabled={!dirty} onClick={() => void save()}>
          Save access
        </button>
      </SectionHead>
      <form
        className="fin-inline-form fin-pad"
        onSubmit={(e) => {
          e.preventDefault();
          add();
        }}
      >
        <input className="ui-input ui-input-small" placeholder="GitHub login or email" aria-label="GitHub login or email of the person to add" value={adding} onChange={(e) => setAdding(e.target.value)} />
        <select className="ui-input ui-input-small" aria-label="Role of the person to add" value={addRole} onChange={(e) => setAddRole(e.target.value)}>
          {ROLES.map((r) => (
            <option key={r.value} value={r.value}>
              {r.label}
            </option>
          ))}
        </select>
        <button type="submit" className="ui-btn ui-btn-small" disabled={!adding.trim()}>
          Add
        </button>
      </form>
      {ids.length === 0 ? (
        <p className="ui-faint fin-pad">Nobody is listed yet; the administrators from the server's settings keep access.</p>
      ) : (
        <table className="fin-table fin-table-list">
          <thead>
            <tr>
              <th scope="col">Person</th>
              <th scope="col">Signs in with</th>
              <th scope="col">Role</th>
              <th scope="col">
                <span className="ui-visually-hidden">Remove</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {ids.map((id) => {
              const u = p.users[id];
              const errs = rowProblems(problems, p, `users/${id}`);
              const me = id === access.login;
              return (
                <tr key={id}>
                  <th scope="row">
                    <input className="ui-input ui-input-small" aria-label={`Name of ${id}`} value={u.name ?? ""} placeholder={id} onChange={(e) => setP({ ...p, users: { ...p.users, [id]: { ...u, name: e.target.value } } })} />
                    {me && <span className="ui-faint"> (you)</span>}
                    {errs.length > 0 && <div className="ui-danger-text">{errs.join(" ")}</div>}
                  </th>
                  <td>{[u.github ? `GitHub ${u.github}` : "", ...(u.emails ?? [])].filter(Boolean).join(", ") || id}</td>
                  <td>
                    <select className="ui-input ui-input-small" aria-label={`Role of ${u.name || id}`} value={roleOf(p, id)} onChange={(e) => setP(setUserRole(p, id, e.target.value))}>
                      <option value="">No access</option>
                      {ROLES.map((r) => (
                        <option key={r.value} value={r.value}>
                          {r.label}
                        </option>
                      ))}
                    </select>
                  </td>
                  <td>
                    <IconButton icon="trash" label={`Remove ${u.name || id}`} onClick={() => setP(removeUser(p, id))} />
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
      <Modal
        open={confirm !== null}
        onClose={() => setConfirm(null)}
        title="Take away access?"
        footer={
          <>
            <button type="button" className="ui-btn" onClick={() => setConfirm(null)}>
              Keep editing
            </button>
            <button type="button" className="ui-btn ui-btn-danger" onClick={() => void save(true)}>
              Save anyway
            </button>
          </>
        }
      >
        <p>{confirm}</p>
      </Modal>
    </>
  );
}
