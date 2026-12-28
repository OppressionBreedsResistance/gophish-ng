import mark from "../brand/mark.svg";
import { useState } from "preact/hooks";
import { boot } from "./api.ts";
import type { IconName } from "./icons.ts";
import { Button, Icon, type Kids, Notice, Overlays } from "./ui.tsx";

const NAV: { title?: string; items: [string, string, IconName][]; admin?: boolean }[] = [
  { items: [["/", "Dashboard", "home"], ["/campaigns", "Campaigns", "target"]] },
  { title: "Materials", items: [["/groups", "Recipients", "users"], ["/templates", "Email templates", "mail"], ["/landing_pages", "Landing pages", "globe"], ["/sending_profiles", "Sending profiles", "server"]] },
  { title: "Administration", admin: true, items: [["/users", "Users", "user"], ["/webhooks", "Webhooks", "webhook"]] },
];

export const Logo = () => <a class="logo" href="/"><span class="mark" dangerouslySetInnerHTML={{ __html: mark }} /><span><b>gophish</b>-ng</span></a>;

type Theme = "system" | "light" | "dark";
const NEXT: Record<Theme, Theme> = { system: "light", light: "dark", dark: "system" };

function ThemeButton() {
  const [theme, setTheme] = useState<Theme>((localStorage.getItem("gophish.theme") as Theme | null) ?? "system");
  const change = () => {
    const t = NEXT[theme];
    setTheme(t);
    localStorage.setItem("gophish.theme", t);
    if (t === "system") delete document.documentElement.dataset.theme;
    else document.documentElement.dataset.theme = t;
  };
  return <Button kind="quiet" icon={theme === "system" ? "monitor" : theme === "light" ? "sun" : "moon"} label={`Theme: ${theme}`} onClick={change} />;
}

export function Shell({ children }: { children: Kids }) {
  const [open, setOpen] = useState(false);
  const path = location.pathname;
  const here = (href: string) => path === href || (href !== "/" && path.startsWith(`${href}/`));
  return (
    <div class={`shell${open ? " nav-open" : ""}`}>
      <a class="skip" href="#main">Skip to content</a>
      <aside class="side">
        <div class="side-top"><Logo /><Button kind="quiet" icon="menu" label="Menu" onClick={() => setOpen(!open)} /></div>
        <nav aria-label="Main">
          {NAV.filter((s) => !s.admin || boot.admin).map((s) => (
            <div key={s.title}>
              {s.title && <h2>{s.title}</h2>}
              {s.items.map(([href, label, icon]) => <a key={href} href={href} aria-current={here(href) ? "page" : undefined}><Icon name={icon} />{label}</a>)}
            </div>
          ))}
          <div class="side-end">
            <a href="/settings" aria-current={here("/settings") ? "page" : undefined}><Icon name="settings" />Settings</a>
            <a href="https://oppressionbreedsresistance.github.io/gophish-ng/" target="_blank" rel="noreferrer"><Icon name="book" />Documentation</a>
          </div>
        </nav>
        <div class="side-user"><Icon name="user" /><span title={boot.user}>{boot.user}</span><ThemeButton /><Button kind="quiet" icon="logout" label="Log out" href="/logout" /></div>
      </aside>
      <main id="main">
        {boot.flashes?.map((f, i) => <Notice key={i} level={f.Type === "danger" ? "error" : f.Type === "success" ? "ok" : f.Type === "warning" ? "warn" : "info"}>{f.Message}</Notice>)}
        {children}
      </main>
      <Overlays />
    </div>
  );
}
