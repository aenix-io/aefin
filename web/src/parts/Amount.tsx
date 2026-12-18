// Money on screen: tabular numerals, the currency's decimals, negatives in
// red with a real minus; the payment amount and USD side by side where both
// matter.

import { money, moneyShort, negative } from "../fmt";
import type { Txn } from "../types";

export function Amount({ value, currency, short, plus, className }: { value: string | null | undefined; currency: string; short?: boolean; plus?: boolean; className?: string }) {
  const neg = negative(value);
  return <span className={`ui-tnum fin-amount${neg ? " fin-neg" : ""}${className ? ` ${className}` : ""}`}>{short ? moneyShort(value, currency) : money(value, currency, { plus })}</span>;
}

/** TxnAmounts: the payment amount, and USD under it when it differs. */
export function TxnAmounts({ txn, entityCurrency }: { txn: Txn; entityCurrency?: string }) {
  return (
    <span className="fin-amounts">
      <Amount value={txn.amount} currency={txn.currency} />
      {entityCurrency && entityCurrency !== txn.currency && entityCurrency !== "USD" && <Amount value={txn.entity_amount} currency={entityCurrency} className="fin-amount-sub" />}
      {txn.currency !== "USD" && <Amount value={txn.usd_amount} currency="USD" className="fin-amount-sub" />}
    </span>
  );
}
