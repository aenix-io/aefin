// Setup: the reference data aefin works with, one section per address
// (/setup/{section}), listed on the left; on a phone the list becomes a
// menu above the section.

import { Icon, type IconName } from "@kit";

import { PageHead } from "../parts/ui";
import { SETUP_SECTIONS } from "../routes";
import { useFin } from "../store";
import { AccessSection } from "./setup/Access";
import { Imports } from "./setup/Imports";
import { Crypto, Maps, Rates } from "./setup/Money";
import { Accounts, Contracts, Counterparties, Entities, RecurringSection } from "./setup/Records";
import { Rules, Templates } from "./setup/Rules";
import { Categories, Dims } from "./setup/Taxonomy";

export const SETUP_NAV: Record<string, { label: string; icon: IconName }> = {
  entities: { label: "Entities", icon: "company" },
  accounts: { label: "Accounts", icon: "money" },
  categories: { label: "Categories", icon: "tag" },
  dims: { label: "Dimensions", icon: "people" },
  counterparties: { label: "Counterparties", icon: "person" },
  rules: { label: "Rules", icon: "filter" },
  templates: { label: "Templates", icon: "split" },
  maps: { label: "Accountant maps", icon: "file" },
  rates: { label: "Exchange rates", icon: "globe" },
  crypto: { label: "Crypto holdings", icon: "chart" },
  contracts: { label: "Contracts", icon: "deal" },
  recurring: { label: "Recurring payments", icon: "calendar" },
  imports: { label: "Imports", icon: "attach" },
  access: { label: "Access", icon: "lock" },
};

export function Setup() {
  const { route, navigate, canAdmin } = useFin();
  const section = (SETUP_SECTIONS as readonly string[]).includes(route.id ?? "") ? (route.id as string) : "entities";
  const sections = SETUP_SECTIONS.filter((s) => s !== "access" || canAdmin);
  return (
    <div className="fin-page fin-setup">
      <PageHead title="Setup" />
      <div className="fin-setup-body">
        <nav className="fin-setup-nav" aria-label="Setup sections">
          <ul>
            {sections.map((s) => (
              <li key={s}>
                <a
                  href={`/setup/${s}`}
                  aria-current={s === section ? "page" : undefined}
                  className={s === section ? "fin-on" : undefined}
                  onClick={(e) => {
                    e.preventDefault();
                    navigate(`/setup/${s}`);
                  }}
                >
                  <Icon name={SETUP_NAV[s].icon} size={14} /> {SETUP_NAV[s].label}
                </a>
              </li>
            ))}
          </ul>
          <select className="ui-input fin-setup-select" aria-label="Setup section" value={section} onChange={(e) => navigate(`/setup/${e.target.value}`)}>
            {sections.map((s) => (
              <option key={s} value={s}>
                {SETUP_NAV[s].label}
              </option>
            ))}
          </select>
        </nav>
        <div className="fin-setup-main">
          <Section id={section} />
        </div>
      </div>
    </div>
  );
}

function Section({ id }: { id: string }) {
  switch (id) {
    case "accounts":
      return <Accounts />;
    case "categories":
      return <Categories />;
    case "dims":
      return <Dims />;
    case "counterparties":
      return <Counterparties />;
    case "rules":
      return <Rules />;
    case "templates":
      return <Templates />;
    case "maps":
      return <Maps />;
    case "rates":
      return <Rates />;
    case "crypto":
      return <Crypto />;
    case "contracts":
      return <Contracts />;
    case "recurring":
      return <RecurringSection />;
    case "imports":
      return <Imports />;
    case "access":
      return <AccessSection />;
    default:
      return <Entities />;
  }
}
