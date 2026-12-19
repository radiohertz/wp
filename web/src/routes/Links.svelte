<script lang="ts">
  import { onMount } from 'svelte';
  import AdminHeader from '../components/AdminHeader.svelte';
  import { api } from '../lib/api';
  import { relDate } from '../lib/format';
  import type { ShareLink } from '../lib/messages';
  import { toast } from '../lib/toast.svelte';

  let links = $state<ShareLink[]>([]);
  let label = $state('');
  let expires = $state('168');
  let maxUses = $state('');
  let created = $state<{ label: string; url: string } | null>(null);
  let copied = $state(false);
  let kickOnRevoke = $state(localStorage.getItem('wp_kick_on_revoke') !== '0');
  let busy = $state(false);

  async function load() {
    try {
      links = (await api.get<{ links: ShareLink[] }>('/api/admin/links')).links;
    } catch (e: any) {
      toast.show(e.message);
    }
  }
  onMount(() => {
    load();
    const t = setInterval(load, 10_000); // keep "in room now" fresh
    return () => clearInterval(t);
  });
  $effect(() => localStorage.setItem('wp_kick_on_revoke', kickOnRevoke ? '1' : '0'));

  async function create(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    try {
      const res = await api.post<{ link: ShareLink; url: string }>('/api/admin/links', {
        label,
        expiresInHours: Number(expires),
        maxUses: Number(maxUses) || 0,
      });
      created = { label: res.link.label, url: res.url };
      copied = false;
      label = '';
      maxUses = '';
      load();
    } catch (err: any) {
      toast.show(err.message);
    } finally {
      busy = false;
    }
  }

  async function copy() {
    if (!created) return;
    try {
      await navigator.clipboard.writeText(created.url);
      copied = true;
    } catch {
      toast.show('Copy failed: select the link and copy it by hand.');
    }
  }

  async function revoke(l: ShareLink) {
    const extra = kickOnRevoke && l.inRoom ? ` ${l.inRoom} ${l.inRoom === 1 ? 'person' : 'people'} who joined with it will be removed.` : '';
    if (!confirm(`Revoke “${l.label}”? Nobody new can join with it.${extra}`)) return;
    await api.post(`/api/admin/links/${l.id}/revoke`, { kickSessions: kickOnRevoke }).catch((e) => toast.show(e.message));
    load();
  }

  async function remove(l: ShareLink) {
    if (!confirm(`Delete “${l.label}” from this list? This can't be undone.`)) return;
    await api.del(`/api/admin/links/${l.id}`).catch((e) => toast.show(e.message));
    load();
  }

  const STATUS: Record<ShareLink['status'], { text: string; cls: string }> = {
    active: { text: 'Active', cls: 'chip-green' },
    used_up: { text: 'Used up', cls: 'chip-neutral' },
    expired: { text: 'Expired', cls: 'chip-neutral' },
    revoked: { text: 'Revoked', cls: 'chip-red' },
  };
</script>

<div class="page">
  <AdminHeader />
  <div class="content">
    <div class="heading">
      <h1>Share links</h1>
      <span class="muted">Anyone with an active link can join the room as a guest.</span>
    </div>

    <form class="card create" onsubmit={create}>
      <div class="field grow2">
        <label for="label">Label</label>
        <input id="label" class="input" bind:value={label} placeholder="e.g. Friday crew" maxlength="60" />
      </div>
      <div class="field grow1">
        <label for="exp">Expires</label>
        <select id="exp" class="input" bind:value={expires}>
          <option value="24">In 24 hours</option>
          <option value="168">In 7 days</option>
          <option value="720">In 30 days</option>
          <option value="0">Never</option>
        </select>
      </div>
      <div class="field grow1">
        <label for="uses">Max uses</label>
        <input id="uses" class="input" type="number" min="1" bind:value={maxUses} placeholder="Unlimited" />
      </div>
      <button class="btn btn-primary create-btn" disabled={busy}>Create link</button>
    </form>

    {#if created}
      <div class="created" role="status">
        <div class="created-text">
          <span class="created-title">Link created for “{created.label}”</span>
          <span class="mono url">{created.url}</span>
          <span class="created-hint">Copy it now. Only a hash is stored, so it can't be shown again.</span>
        </div>
        <button class="btn copy" onclick={copy}>{copied ? 'Copied' : 'Copy link'}</button>
      </div>
    {/if}

    <div class="table-wrap">
      <table class="t">
        <thead>
          <tr>
            <th scope="col" style="width: 26%">Label</th>
            <th scope="col" style="width: 14%">Status</th>
            <th scope="col" style="width: 12%">Uses</th>
            <th scope="col" style="width: 16%">Expires</th>
            <th scope="col" style="width: 12%">In room now</th>
            <th scope="col" style="width: 20%; text-align: right">Actions</th>
          </tr>
        </thead>
        <tbody>
          {#each links as l (l.id)}
            <tr>
              <th scope="row">
                <div class="lbl"><span>{l.label}</span><span class="sub">Created {relDate(l.createdAt)}</span></div>
              </th>
              <td><span class="chip {STATUS[l.status].cls}">{STATUS[l.status].text}</span></td>
              <td class="tabular">{l.uses} / {l.maxUses ?? '∞'}</td>
              <td>{l.expiresAt ? relDate(l.expiresAt) : 'Never'}</td>
              <td class="tabular">{l.inRoom}</td>
              <td style="text-align: right">
                {#if l.status === 'active' || l.status === 'used_up'}
                  <button class="btn btn-danger btn-sm" onclick={() => revoke(l)}>Revoke</button>
                {:else}
                  <button class="btn btn-sm" onclick={() => remove(l)}>Delete</button>
                {/if}
              </td>
            </tr>
          {:else}
            <tr><td colspan="6" class="muted empty">No links yet. Create one above and send it to your friends.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>

    <label class="check"><input type="checkbox" bind:checked={kickOnRevoke} />When I revoke a link, also remove everyone who joined with it</label>
  </div>
</div>

<style>
  .content { flex: 1; width: 100%; max-width: 1120px; margin: 0 auto; padding: 32px 24px; display: flex; flex-direction: column; gap: 24px; }
  .heading { display: flex; flex-direction: column; gap: 4px; }
  .heading h1 { font-size: 28px; }
  .create { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 16px; padding: 20px; }
  .grow2 { flex: 2 1 240px; }
  .grow1 { flex: 1 1 150px; }
  .create-btn { height: 44px; }
  .created { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; padding: 16px 20px; border-radius: var(--radius-lg); background: var(--green-soft); border: 1px solid #1f4a31; }
  .created-text { flex: 1 1 360px; min-width: 0; display: flex; flex-direction: column; gap: 4px; }
  .created-title { font-weight: 600; color: var(--green-text); }
  .url { font-size: 13px; color: #e6f5ea; word-break: break-all; user-select: all; }
  .created-hint { font-size: 12px; color: #a8d5b5; }
  .copy { background: var(--green-dot); border-color: var(--green-dot); color: var(--bg); font-weight: 600; }
  .copy:hover:not(:disabled) { background: #52c482; color: var(--bg); }
  .table-wrap { overflow-x: auto; }
  .t { width: 100%; min-width: 760px; border-collapse: separate; border-spacing: 0; overflow: clip; border-radius: var(--radius-lg); background: var(--surface); }
  .t th, .t td { padding: 14px 16px; border-bottom: 1px solid var(--line); text-align: left; vertical-align: middle; }
  .t thead th { font-size: 12px; font-weight: 500; color: var(--muted); background: var(--surface-2); }
  .t tbody tr:last-child th, .t tbody tr:last-child td { border-bottom: 0; }
  .t th[scope='row'] { font-weight: 500; }
  .lbl { display: flex; flex-direction: column; gap: 2px; }
  .sub { font-size: 12px; color: var(--muted); font-weight: 400; }
  .empty { text-align: center !important; padding: 28px !important; }
  .check { display: flex; align-items: center; gap: 10px; color: var(--text-2); }
  .check input { width: 18px; height: 18px; accent-color: var(--green); }
</style>
