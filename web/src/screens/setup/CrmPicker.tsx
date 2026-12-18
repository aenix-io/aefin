// A CRM company picker: type part of a name, pick the company; the value
// stored is the CRM's company id.

import { useEffect, useRef, useState } from "react";

import { Icon, OptionList, Popover } from "@kit";

import { useFin } from "../../store";
import { crmBase, searchCompanies, type CrmCompany } from "./crm";

export function CrmPicker({ value, name, onChange, disabled, label = "CRM company" }: { value: string; name?: string; onChange: (id: string, name: string) => void; disabled?: boolean; label?: string }) {
  const { access } = useFin();
  const ref = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const [found, setFound] = useState<CrmCompany[]>([]);
  const [error, setError] = useState("");
  useEffect(() => {
    if (!open || q.trim().length < 2) {
      setFound([]);
      return;
    }
    const ctl = new AbortController();
    const t = window.setTimeout(() => {
      setError("");
      searchCompanies(crmBase(access.links ?? []), q.trim(), ctl.signal)
        .then(setFound)
        .catch((e: Error) => e.name !== "AbortError" && setError(e.message));
    }, 200);
    return () => {
      ctl.abort();
      window.clearTimeout(t);
    };
  }, [q, open, access.links]);
  return (
    <>
      <span className="fin-inline-form">
        <button ref={ref} type="button" className="ui-btn ui-btn-small" disabled={disabled} onClick={() => setOpen(true)} aria-label={`${label}: ${name || value || "none"}`}>
          <Icon name="company" size={14} /> {name || value || "Link a CRM company"}
        </button>
        {value && !disabled && (
          <button type="button" className="ui-link-btn" onClick={() => onChange("", "")}>
            Unlink
          </button>
        )}
      </span>
      <Popover open={open} onClose={() => setOpen(false)} anchor={ref} label={label} width={360}>
        <div className="fin-pop-form">
          <input className="ui-input" autoFocus placeholder="Find a company…" aria-label="Find a company in the CRM" value={q} onChange={(e) => setQ(e.target.value)} />
          {error && <p className="ui-danger-text">{error}</p>}
          <OptionList
            options={found.map((c) => ({ value: c.id, label: c.name, hint: c.domain }))}
            selected={value ? [value] : []}
            onPick={(id) => {
              onChange(id, found.find((c) => c.id === id)?.name ?? id);
              setOpen(false);
            }}
            onClose={() => setOpen(false)}
            label="Companies"
          />
        </div>
      </Popover>
    </>
  );
}
