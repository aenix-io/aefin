// Pickers used in place: the category tree (type to filter, Enter sets),
// a dimension value (pick the kind, then pick or create the value), a
// template, and the chips that show a split's dimensions.

import { useMemo, useRef, useState, type RefObject } from "react";

import { Chip, Icon, OptionList, Popover, useToast, type Option } from "@kit";

import { api, errorText } from "../api";
import { useFin } from "../store";
import type { Dims } from "../types";

export const DIM_ORDER = ["person", "team", "customer", "project", "deal", "stream", "cost_type"];

/** CategoryPopover: the category tree in a popover over anchor. */
export function CategoryPopover({ anchor, open, onClose, onPick, value }: { anchor: RefObject<HTMLElement | null>; open: boolean; onClose: () => void; onPick: (id: string) => void; value?: string }) {
  const { look } = useFin();
  const options = useMemo(() => look.categoryOptions.map((o) => ({ ...o, label: o.label.trim() ? o.label : o.value })), [look]);
  return (
    <Popover open={open} onClose={onClose} anchor={anchor} label="Category" className="ui-select-pop" width={340}>
      <OptionList options={options} selected={value ? [value] : []} onPick={onPick} onClose={onClose} label="Category" placeholder="Type to find a category…" />
    </Popover>
  );
}

/** CategoryButton: a category as a chip that opens the tree. */
export function CategoryButton({ value, onChange, disabled, label = "Category" }: { value: string; onChange: (id: string) => void; disabled?: boolean; label?: string }) {
  const { look } = useFin();
  const ref = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const cat = look.category.get(value);
  return (
    <>
      <button ref={ref} type="button" className="fin-cat-btn" disabled={disabled} aria-haspopup="dialog" aria-expanded={open} aria-label={`${label}: ${cat ? look.catLabel(value) : "not set"}`} onClick={() => setOpen(true)}>
        {cat ? <span className="fin-cat-name">{look.catLabel(value)}</span> : <span className="ui-placeholder">Choose a category</span>}
        {!disabled && <Icon name="chevron-down" size={12} />}
      </button>
      <CategoryPopover anchor={ref} open={open} onClose={() => setOpen(false)} value={value} onPick={(id) => onChange(id)} />
    </>
  );
}

/** useCreateDimValue: a new value of a dimension, created from a picker. */
export function useCreateDimValue() {
  const { reloadMeta, canWrite } = useFin();
  const { toast } = useToast();
  return canWrite
    ? async (kind: string, name: string): Promise<string | null> => {
        try {
          const r = await api.addDimValue(kind, { id: "", name });
          await reloadMeta();
          return r.value.id;
        } catch (e) {
          toast({ text: `The value was not added. ${errorText(e)}`, tone: "error" });
          return null;
        }
      }
    : null;
}

/** DimPopover: pick the dimension, then pick or create its value. */
export function DimPopover({ anchor, open, onClose, onPick, kind: fixedKind }: { anchor: RefObject<HTMLElement | null>; open: boolean; onClose: () => void; onPick: (kind: string, value: string) => void; kind?: string }) {
  const { meta } = useFin();
  const create = useCreateDimValue();
  const [kind, setKind] = useState<string | null>(fixedKind ?? null);
  const kinds: Option[] = [...meta.dims].sort((a, b) => rank(a.id) - rank(b.id)).map((d) => ({ value: d.id, label: d.name }));
  const dim = meta.dims.find((d) => d.id === kind);
  const values: Option[] = (dim?.values ?? []).filter((v) => !v.archived).map((v) => ({ value: v.id, label: v.name }));
  const close = () => {
    setKind(fixedKind ?? null);
    onClose();
  };
  return (
    <Popover open={open} onClose={close} anchor={anchor} label={dim ? dim.name : "Dimension"} className="ui-select-pop" width={300}>
      {!dim ? (
        <OptionList key="kinds" options={kinds} selected={[]} onPick={(v) => setKind(v)} onClose={() => undefined} label="Dimension" placeholder="Person, team, customer…" />
      ) : (
        <>
          {!fixedKind && (
            <button type="button" className="ui-link-btn fin-pop-back" onClick={() => setKind(null)}>
              <Icon name="chevron-left" size={12} /> {dim.name}
            </button>
          )}
          <OptionList
            key={dim.id}
            options={values}
            selected={[]}
            onPick={(v) => {
              onPick(dim.id, v);
              close();
            }}
            onCreate={
              create
                ? async (name) => {
                    const id = await create(dim.id, name);
                    if (id) {
                      onPick(dim.id, id);
                    }
                    close();
                  }
                : undefined
            }
            onClose={close}
            label={dim.name}
            placeholder={`Find or add a ${dim.name.toLowerCase()}…`}
          />
        </>
      )}
    </Popover>
  );
}

function rank(id: string): number {
  const i = DIM_ORDER.indexOf(id);
  return i < 0 ? 99 : i;
}

/** DimChips: a split's dimensions as chips, removable when onRemove is set. */
export function DimChips({ dims, onRemove }: { dims?: Dims; onRemove?: (kind: string) => void }) {
  const { look } = useFin();
  const entries = Object.entries(dims ?? {})
    .filter(([, v]) => v)
    .sort(([a], [b]) => rank(a) - rank(b));
  if (!entries.length) {
    return null;
  }
  return (
    <span className="fin-chips">
      {entries.map(([k, v]) => (
        <Chip key={k} hue="gray" title={look.dim.get(k)?.name ?? k} onRemove={onRemove ? () => onRemove(k) : undefined} removeLabel={`Remove ${look.dim.get(k)?.name ?? k}`}>
          {look.dimName(k, v)}
        </Chip>
      ))}
    </span>
  );
}

/** TemplatePopover: the split templates. */
export function TemplatePopover({ anchor, open, onClose, onPick }: { anchor: RefObject<HTMLElement | null>; open: boolean; onClose: () => void; onPick: (id: string) => void }) {
  const { meta, look } = useFin();
  const options = meta.templates.map((t) => ({ value: t.id, label: t.name, hint: t.parts.map((p) => `${look.catName(p.category)}${p.share ? ` ${Math.round(Number(p.share) * 100)}%` : ""}`).join(", ") }));
  return (
    <Popover open={open} onClose={onClose} anchor={anchor} label="Template" className="ui-select-pop" width={360}>
      <OptionList options={options} selected={[]} onPick={onPick} onClose={onClose} label="Template" placeholder="Find a template…" />
    </Popover>
  );
}

/** useToastError: a toast for a failed action. */
export function useToastError() {
  const { toast } = useToast();
  return (what: string, e: unknown) => toast({ text: `${what} ${errorText(e)}`, tone: "error" });
}
