import { type ComponentType, render } from "preact";
import { boot } from "./api.ts";
import { Shell } from "./shell.tsx";
import { Notice, toast } from "./ui.tsx";

type PageModule = { default: ComponentType<{ id: number }> };
// Every address is a real page load, so back, bookmarks and new tabs simply work.
const ROUTES: [RegExp, () => Promise<PageModule>][] = [
  [/^\/$/, () => import("./pages/dashboard.tsx")],
  [/^\/campaigns$/, () => import("./pages/campaigns.tsx")],
  [/^\/campaigns\/new$/, () => import("./pages/campaign-new.tsx")],
  [/^\/campaigns\/(\d+)$/, () => import("./pages/campaign.tsx")],
  [/^\/groups$/, () => import("./pages/groups.tsx")],
  [/^\/groups\/(\d+|new)$/, () => import("./pages/group.tsx")],
  [/^\/templates$/, () => import("./pages/templates.tsx")],
  [/^\/templates\/(\d+|new)$/, () => import("./pages/template.tsx")],
  [/^\/landing_pages$/, () => import("./pages/landing-pages.tsx")],
  [/^\/landing_pages\/(\d+|new)$/, () => import("./pages/landing-page.tsx")],
  [/^\/sending_profiles$/, () => import("./pages/profiles.tsx")],
  [/^\/sending_profiles\/(\d+|new)$/, () => import("./pages/profile.tsx")],
  [/^\/settings$/, () => import("./pages/settings.tsx")],
  [/^\/users$/, () => import("./pages/users.tsx")],
  [/^\/webhooks$/, () => import("./pages/webhooks.tsx")],
];

async function start() {
  const root = document.getElementById("app")!;
  document.title = `${boot.title} · gophish-ng`;
  for (const [re, load] of ROUTES) {
    const m = location.pathname.match(re);
    if (!m) continue;
    try {
      const Page = (await load()).default;
      render(<Shell><Page id={Number(m[1]) || 0} /></Shell>, root);
    } catch (e) {
      console.error(e);
      render(<Shell><Notice level="error">This page couldn't be loaded. Reload it to try again.</Notice></Shell>, root);
    }
    const message = sessionStorage.getItem("gophish.toast");
    if (message) {
      sessionStorage.removeItem("gophish.toast");
      toast(message);
    }
    return;
  }
}
void start();
