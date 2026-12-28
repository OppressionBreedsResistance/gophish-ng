import { useState } from "preact/hooks";
import { api, boot, postForm } from "../api.ts";
import { NewPassword } from "../components/password.tsx";
import { errorText, fmtDate, useLoad } from "../lib.ts";
import type { User } from "../types.ts";
import { Button, Check, confirm, Dialog, Head, Notice, Pick, Ready, Table, Text, toast } from "../ui.tsx";

export default function Users() {
  const load = useLoad(api.users.list);
  const [edit, setEdit] = useState<User | "new">();
  const swap = async (u: User) => {
    const ok = await confirm({
      title: `Switch to ${u.username}?`, action: "Switch account", body: <p>You are signed out of your account and see gophish as {u.username} does. To come back, log out and sign in again.</p>,
      run: async () => { if (!(await postForm("/impersonate", { username: u.username })).ok) throw new Error("Couldn't switch the account."); },
    });
    if (ok) location.assign("/");
  };
  const turnOff = async (u: User) => {
    const ok = await confirm({ title: `Turn off two-factor authentication for ${u.username}?`, action: "Turn off", danger: true, run: () => api.users.turnOffTwoFactor(u.id), body: <p>Do this when they lost their phone and their recovery codes. Their password alone is then enough to sign in, until they turn it on again.</p> });
    if (ok) { toast(`Two-factor authentication is off for ${u.username}`); await load.reload(); }
  };
  const remove = async (u: User) => {
    const ok = await confirm({ title: `Delete ${u.username}?`, action: "Delete user", danger: true, run: () => api.users.remove(u.id), body: <p>This also deletes everything the user created: campaigns with their results, templates, pages, profiles and groups.</p> });
    if (ok) { toast(`Deleted ${u.username}`); await load.reload(); }
  };
  return (
    <>
      <Head title="Users" actions={<Button kind="primary" icon="plus" onClick={() => setEdit("new")}>New user</Button>} />
      <Ready load={load}>{(rows) => (
        <Table rows={rows} id={(u) => u.id} search={(u) => u.username} placeholder="Search users" sort={["name", 1]} columns={[
          { key: "name", title: "User", sort: (u) => u.username, cell: (u) => <button type="button" class="link" onClick={() => setEdit(u)}>{u.username}</button> },
          { key: "role", title: "Role", sort: (u) => u.role.name, cell: (u) => u.role.name },
          { key: "state", title: "State", cell: (u) => (u.account_locked ? "Locked" : u.password_change_required ? "Has to set a password" : "Active") },
          { key: "2fa", title: "Two-factor", sort: (u) => Number(u.two_factor_enabled), cell: (u) => (u.two_factor_enabled ? "On" : "Off") },
          { key: "login", title: "Last sign-in", class: "nowrap", sort: (u) => u.last_login, cell: (u) => fmtDate(u.last_login) },
          { key: "actions", title: <span class="sr">Actions</span>, class: "shrink", cell: (u) => (
            <div class="row-actions">
              {u.username !== boot.user && <Button kind="quiet" icon="swap" label={`Switch to ${u.username}`} onClick={() => void swap(u)} />}
              {u.two_factor_enabled && u.username !== boot.user && <Button kind="quiet" icon="unlock" label={`Turn off two-factor authentication for ${u.username}`} onClick={() => void turnOff(u)} />}
              <Button kind="quiet" icon="pencil" label={`Edit ${u.username}`} onClick={() => setEdit(u)} />
              {u.username !== "admin" && <Button kind="quiet" icon="trash" label={`Delete ${u.username}`} onClick={() => void remove(u)} />}
            </div>
          ) },
        ]} />
      )}</Ready>
      {edit && <UserDialog user={edit === "new" ? undefined : edit} onClose={() => setEdit(undefined)} onSaved={async (name) => { setEdit(undefined); toast(`Saved ${name}`); await load.reload(); }} />}
    </>
  );
}

function UserDialog({ user, onClose, onSaved }: { user?: User; onClose: () => void; onSaved: (name: string) => Promise<void> }) {
  const [u, setU] = useState({ username: user?.username ?? "", role: user?.role.slug ?? "user", password_change_required: user?.password_change_required ?? true, account_locked: user?.account_locked ?? false });
  const [password, setPassword] = useState("");
  const [again, setAgain] = useState("");
  const [error, setError] = useState("");
  const own = user?.username === boot.user;
  const save = async () => {
    setError("");
    try {
      if (password !== again) throw new Error("The passwords are not the same.");
      await api.users.save({ id: user?.id, ...u, username: u.username.trim(), password });
    } catch (e) {
      setError(errorText(e));
      return;
    }
    // The page shows the old name and role
    if (own) location.reload();
    else await onSaved(u.username);
  };
  return (
    <Dialog title={user ? `Edit ${user.username}` : "New user"} onClose={onClose} footer={<><Button onClick={onClose}>Cancel</Button><Button kind="primary" disabled={!u.username.trim() || (!user && !password)} onClick={save}>Save user</Button></>}>
      <Text label="Username" value={u.username} disabled={user?.username === "admin"} onValue={(username) => setU({ ...u, username })} />
      {own ? <p class="soft">Change your own password in <a href="/settings">Settings</a>.</p> : <>
      <NewPassword label={user ? "New password" : "Password"} hint={user ? "Leave empty to keep the current one." : "At least 8 characters."} value={password} onValue={setPassword} />
      <Text label="Password again" type="password" autocomplete="new-password" value={again} onValue={setAgain} error={again && again !== password ? "The passwords are not the same." : undefined} />
      {user && password && <p class="soft">This signs {user.username} out everywhere and replaces their API key.</p>}
      </>}
      <Pick label="Role" value={u.role} onValue={(role) => setU({ ...u, role })} options={[{ value: "user", label: "User" }, { value: "admin", label: "Admin" }]} hint="Admins also manage users and webhooks." />
      <Check label="Ask for a new password at the next sign-in" checked={u.password_change_required} onChange={(v) => setU({ ...u, password_change_required: v })} />
      {!own && <Check label="Lock the account" hint={user ? "Signs them out at once. Their API key stops working too." : undefined} checked={u.account_locked} onChange={(v) => setU({ ...u, account_locked: v })} />}
      {error && <Notice level="error">{error}</Notice>}
    </Dialog>
  );
}
