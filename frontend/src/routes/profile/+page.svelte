<script lang="ts">
  import { goto, invalidateAll } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { tick, untrack } from 'svelte';
  import {
    MEMBER_CONFLICT_NOTICE,
    createApiClient,
    isMemberConflict,
    isPasswordChangeGate,
    type ApiError,
    type ProfileBasics,
    type ProfileData,
    type ProfileEntry,
    type ProfileSection
  } from '#lib/api/client.ts';
  import HistoryDrawer from '#lib/history/HistoryDrawer.svelte';
  import BasicsForm from '#lib/profile/BasicsForm.svelte';
  import DefinitionForm from '#lib/profile/DefinitionForm.svelte';
  import SectionControls from '#lib/profile/SectionControls.svelte';
  import ReorderButtons from '#lib/profile/ReorderButtons.svelte';
  import SectionTitleForm from '#lib/profile/SectionTitleForm.svelte';
  import {
    withEntryOrder,
    withSavedEntry,
    withSavedSection,
    withSectionOrder,
    withoutEntry,
    withoutSection
  } from '#lib/profile/profile-merge.ts';
  import { displayFlag, formatDateRange } from '#lib/profile/definition-form.ts';
  import {
    entryHeading,
    entryHighlights,
    entryLevel,
    entrySubtitle,
    entrySummary,
    entryTags,
    featuredFirst
  } from '#lib/profile/entry-display.ts';
  import {
    REORDER_UNREACHABLE_NOTICE,
    moveNeighbour,
    reorderProblem,
    swapRequest,
    type Direction,
    type ReorderProblem
  } from '#lib/profile/reorder.ts';
  import '#lib/profile/confirm-dialog.css';
  import type { PageData } from './$types';

  type EntryEditor =
    | { mode: 'new'; sectionId: string }
    // snapshot and index keep the form (and its unsaved input) on screen if a refresh no longer
    // lists the entry because it was deleted elsewhere.
    | { mode: 'edit'; entryId: string; sectionId: string; snapshot: ProfileEntry; index: number };
  type ReloadResult = 'reloaded' | 'failed' | 'closed';

  let { data }: { data: PageData } = $props();

  // A failed refresh keeps the last loaded profile on screen, so open forms and their unsaved input
  // survive it; only a failed first load shows the error screen.
  let lastProfile = $state<ProfileData | null>(null);
  // Belongs to the profile on screen, which a failed refresh can leave older than `data`.
  let memberId = $state(untrack(() => data.memberId));
  $effect.pre(() => {
    if (data.profile) {
      lastProfile = data.profile;
      memberId = data.memberId;
    } else if (data.memberConflict) {
      // A refused read means the held copy may belong to another account; drop it.
      lastProfile = null;
    }
  });
  const profile = $derived(data.profile ?? lastProfile);
  const refreshError = $derived(data.profile ? null : data.error);
  let retrying = $state(false);
  // Bumped after each completed save so the History drawer reloads its first page.
  let historyRefresh = $state(0);
  // Bumped after a restore. Open editors copy their values when they mount, so each one remounts
  // from the restored profile instead of keeping a draft that no longer matches the server.
  let restoreEpoch = $state(0);
  let activeAnchor = $state('basics');
  let editingBasics = $state(false);
  let basicsStatus = $state('');
  let editButton = $state<HTMLButtonElement | null>(null);

  async function startEditing() {
    basicsStatus = '';
    editingBasics = true;
    await tick();
    document.getElementById('basics-name')?.focus();
  }

  async function stopEditing(status: string) {
    editingBasics = false;
    basicsStatus = status;
    await tick();
    editButton?.focus();
  }

  async function handleBasicsSaved() {
    await invalidateAll();
    historyRefresh++;
    await stopEditing('Basics saved.');
  }

  let entryEditor = $state<EntryEditor | null>(null);

  function handleRestored() {
    // An editor whose entry or section the restore removed has nothing left to edit; keeping it
    // would also leave every Add Entry button disabled.
    const editor = entryEditor;
    if (editor) {
      const gone =
        editor.mode === 'edit'
          ? !findEntry(editor.entryId)
          : !profile?.sections.some((s) => s.id === editor.sectionId);
      if (gone) entryEditor = null;
    }
    reorderNotice = null;
    restoreEpoch++;
  }
  let sectionStatus = $state<Record<string, string>>({});

  const definitions = $derived(profile?.field_definitions ?? []);
  const definitionFor = (entryType: string) => definitions.find((d) => d.entry_type === entryType);

  function findEntry(entryId: string): ProfileEntry | undefined {
    for (const section of profile?.sections ?? []) {
      const found = section.entries.find((e) => e.id === entryId);
      if (found) return found;
    }
    return undefined;
  }

  const editedEntry = $derived(
    entryEditor?.mode === 'edit'
      ? (findEntry(entryEditor.entryId) ?? entryEditor.snapshot)
      : undefined
  );

  function sectionRows(section: ProfileSection): ProfileEntry[] {
    const editor = entryEditor;
    if (
      editor?.mode !== 'edit' ||
      editor.sectionId !== section.id ||
      section.entries.some((e) => e.id === editor.entryId)
    ) {
      return section.entries;
    }
    const rows = [...section.entries];
    rows.splice(Math.min(editor.index, rows.length), 0, editor.snapshot);
    return rows;
  }

  function displayRows(section: ProfileSection): ProfileEntry[] {
    const rows = sectionRows(section);
    return section.entry_type === 'skill' ? featuredFirst(rows) : rows;
  }

  function setStatus(sectionId: string, message: string) {
    sectionStatus = { ...sectionStatus, [sectionId]: message };
  }

  async function focusFirstField(idPrefix: string) {
    await tick();
    document
      .querySelector<HTMLElement>(
        `[data-editor="${idPrefix}"] input, [data-editor="${idPrefix}"] select, [data-editor="${idPrefix}"] textarea`
      )
      ?.focus();
  }

  async function openNewEntry(section: ProfileSection) {
    setStatus(section.id, '');
    entryEditor = { mode: 'new', sectionId: section.id };
    await focusFirstField(`new-${section.slug}`);
  }

  async function openEditEntry(section: ProfileSection, entry: ProfileEntry) {
    setStatus(section.id, '');
    entryEditor = {
      mode: 'edit',
      entryId: entry.id,
      sectionId: section.id,
      snapshot: entry,
      index: section.entries.indexOf(entry)
    };
    await focusFirstField(`entry-${entry.id}`);
  }

  async function closeEntryEditor(section: ProfileSection, status: string, focusId: string) {
    entryEditor = null;
    setStatus(section.id, status);
    await tick();
    (document.getElementById(focusId) ?? document.getElementById(`add-${section.slug}`))?.focus();
  }

  async function handleEntrySaved(section: ProfileSection, saved: ProfileEntry, isNew: boolean) {
    await invalidateAll();
    historyRefresh++;
    if (!data.profile && lastProfile) lastProfile = withSavedEntry(lastProfile, section.id, saved);
    await closeEntryEditor(section, isNew ? 'Entry added.' : 'Entry saved.', `edit-${saved.id}`);
  }

  async function reloadForEditor(section: ProfileSection): Promise<ReloadResult> {
    await invalidateAll();
    if (!data.profile) return 'failed';
    if (entryEditor?.mode === 'edit' && !findEntry(entryEditor.entryId)) {
      await closeEntryEditor(section, 'That entry was deleted elsewhere.', `add-${section.slug}`);
      return 'closed';
    }
    return 'reloaded';
  }

  let addingSection = $state(false);
  let addSectionButton = $state<HTMLButtonElement | null>(null);
  // Outlives the section it reports on, so it sits beside Add Section.
  let sectionListStatus = $state('');

  function startAddingSection() {
    sectionListStatus = '';
    addingSection = true;
  }

  async function stopAddingSection() {
    addingSection = false;
    await tick();
    addSectionButton?.focus();
  }

  // A section removed elsewhere would leave its new-entry editor invisible and every Add Entry
  // button disabled.
  function dropOrphanedEditor() {
    const sectionId = entryEditor?.sectionId;
    if (sectionId && !profile?.sections.some((s) => s.id === sectionId)) entryEditor = null;
  }

  async function refreshAfterSectionSave(saved: ProfileSection) {
    await invalidateAll();
    historyRefresh++;
    if (!data.profile && lastProfile) lastProfile = withSavedSection(lastProfile, saved);
  }

  async function handleSectionAdded(saved: ProfileSection) {
    await refreshAfterSectionSave(saved);
    addingSection = false;
    setStatus(saved.id, 'Section added.');
    await tick();
    document.getElementById(`add-${saved.slug}`)?.focus();
  }

  async function handleSectionSaved(saved: ProfileSection, status: string) {
    sectionListStatus = '';
    await refreshAfterSectionSave(saved);
    setStatus(saved.id, status);
  }

  async function handleSectionDeleted(section: ProfileSection, status: string) {
    await invalidateAll();
    historyRefresh++;
    if (!data.profile && lastProfile) lastProfile = withoutSection(lastProfile, section.id);
    dropOrphanedEditor();
    sectionListStatus = status;
    await tick();
    addSectionButton?.focus();
  }

  async function reloadSections(section: ProfileSection): Promise<ReloadResult> {
    await invalidateAll();
    if (!data.profile) return 'failed';
    if (profile?.sections.some((s) => s.id === section.id)) return 'reloaded';
    dropOrphanedEditor();
    sectionListStatus = `${section.title} was deleted elsewhere.`;
    await tick();
    addSectionButton?.focus();
    return 'closed';
  }

  // One reorder at a time: every version on screen is out of date until the refresh after it ends.
  let reordering = $state(false);
  let reorderAnnouncement = $state('');
  // `sectionId` is the card that shows the notice; `rowId` is the section or entry that was moving.
  let reorderNotice = $state<
    (ReorderProblem & { sectionId: string; rowId: string; direction: Direction }) | null
  >(null);
  let reorderNoticeBox = $state<HTMLDivElement | null>(null);

  const skillGroup = (entry: ProfileEntry) => entry.is_featured;

  function entryNeighbour(section: ProfileSection, entry: ProfileEntry, direction: Direction) {
    return moveNeighbour(
      displayRows(section),
      entry.id,
      direction,
      section.entry_type === 'skill' ? skillGroup : undefined
    );
  }

  // The pressed button is disabled once its row reaches the end, so the other one takes focus.
  function focusMoveButton(rowId: string, direction: Direction) {
    const opposite = direction === 'up' ? 'down' : 'up';
    const pressed = document.getElementById(`move-${direction}-${rowId}`) as HTMLButtonElement;
    // Moving a section's card in the DOM closes its menu; reopen it so the button can take focus.
    pressed?.closest<HTMLElement>('[popover]:not(:popover-open)')?.showPopover();
    const target = pressed?.disabled
      ? (document.getElementById(`move-${opposite}-${rowId}`) as HTMLButtonElement)
      : pressed;
    target?.focus();
    return Boolean(target && !target.disabled);
  }

  async function showReorderNotice(
    problem: ReorderProblem,
    sectionId: string,
    rowId: string,
    direction: Direction
  ) {
    reorderNotice = { ...problem, sectionId, rowId, direction };
    // An open section menu would cover the notice.
    document.querySelector<HTMLElement>('[popover]:popover-open')?.hidePopover();
    await tick();
    reorderNoticeBox?.focus();
  }

  // Runs one reorder request. `refresh` shows the saved order and returns what to announce.
  async function saveOrder<T>(
    sectionId: string,
    rowId: string,
    direction: Direction,
    send: () => Promise<{ data?: T; error?: unknown; response: Response }>,
    refresh: (saved: T) => Promise<string>
  ) {
    reordering = true;
    reorderNotice = null;
    reorderAnnouncement = '';
    // A section menu dismissed while the move is saving stays closed. Moving its card also closes
    // it, but silently: only Escape, an outside press, tabbing away or its button fire this event.
    const menu = document
      .getElementById(`move-${direction}-${rowId}`)
      ?.closest<HTMLElement>('[popover]');
    const watch = new AbortController();
    let dismissed = false;
    menu?.addEventListener(
      'beforetoggle',
      (event) => (dismissed ||= (event as ToggleEvent).newState === 'closed'),
      { signal: watch.signal }
    );
    try {
      const { data: saved, error, response } = await send();
      const problem = reorderProblem(response.status, error as ApiError | undefined);
      if (problem?.kind === 'gate') {
        await goto(resolve('/change-password'));
      } else if (problem) {
        await showReorderNotice(problem, sectionId, rowId, direction);
      } else {
        const announcement = await refresh(saved!);
        reorderAnnouncement = announcement;
        await tick();
        if (!dismissed) {
          focusMoveButton(rowId, direction);
        } else if (document.activeElement === document.body) {
          // The card moved after the menu closed, taking focus off its button.
          document
            .querySelector<HTMLElement>(`[popovertarget="${menu?.id}"]`)
            ?.focus({ preventScroll: true });
        }
      }
    } catch {
      const problem = { kind: 'failed', message: REORDER_UNREACHABLE_NOTICE } as const;
      await showReorderNotice(problem, sectionId, rowId, direction);
    } finally {
      watch.abort();
      reordering = false;
    }
  }

  function moveSection(section: ProfileSection, direction: Direction) {
    const sections = profile?.sections ?? [];
    const other = moveNeighbour(sections, section.id, direction);
    if (!other || reordering) return;
    return saveOrder(
      section.id,
      section.id,
      direction,
      () =>
        createApiClient(undefined, memberId).PUT('/api/v1/profile/section-order', {
          body: swapRequest(sections, section.id, other.id)
        }),
      async ({ items }) => {
        await invalidateAll();
        historyRefresh++;
        if (!data.profile && lastProfile) lastProfile = withSectionOrder(lastProfile, items);
        const position = items.findIndex((item) => item.id === section.id) + 1;
        return `${section.title} section moved ${direction}, now ${position} of ${items.length}.`;
      }
    );
  }

  function moveEntry(section: ProfileSection, entry: ProfileEntry, direction: Direction) {
    const other = entryNeighbour(section, entry, direction);
    if (!other || reordering) return;
    return saveOrder(
      section.id,
      entry.id,
      direction,
      () =>
        createApiClient(undefined, memberId).PUT(
          '/api/v1/profile/sections/{section_id}/entry-order',
          {
            params: { path: { section_id: section.id } },
            body: swapRequest(section.entries, entry.id, other.id)
          }
        ),
      async ({ items }) => {
        await invalidateAll();
        historyRefresh++;
        if (!data.profile && lastProfile) {
          lastProfile = withEntryOrder(lastProfile, section.id, items);
        }
        const shown = profile?.sections.find((s) => s.id === section.id);
        const rows = shown ? displayRows(shown) : [];
        const position = rows.findIndex((row) => row.id === entry.id) + 1;
        return `${entryHeading(entry.data)} moved ${direction}, now ${position} of ${rows.length}.`;
      }
    );
  }

  async function reloadAfterReorder() {
    const notice = reorderNotice;
    if (!notice) return;
    await invalidateAll();
    if (!data.profile) return;
    reorderNotice = null;
    dropOrphanedEditor();
    const section = profile?.sections.find((s) => s.id === notice.sectionId);
    if (!section) {
      sectionListStatus = 'That section was deleted elsewhere.';
      await tick();
      addSectionButton?.focus();
      return;
    }
    const rowGone =
      notice.rowId !== section.id && !section.entries.some((e) => e.id === notice.rowId);
    if (rowGone) setStatus(section.id, 'That entry was deleted elsewhere.');
    await tick();
    // A row that is gone, or now alone, has no enabled button left to take focus.
    if (!focusMoveButton(notice.rowId, notice.direction)) {
      document.getElementById(`add-${section.slug}`)?.focus();
    }
  }

  let deleteDialog = $state<HTMLDialogElement | null>(null);
  let keepButton = $state<HTMLButtonElement | null>(null);
  let deleteReloadButton = $state<HTMLButtonElement | null>(null);
  let pendingDelete = $state<{ section: ProfileSection; entry: ProfileEntry } | null>(null);
  let deleting = $state(false);
  let deleteProblem = $state<'conflict' | 'member' | 'error' | null>(null);

  async function askDelete(section: ProfileSection, entry: ProfileEntry) {
    pendingDelete = { section, entry };
    deleteProblem = null;
    await tick();
    deleteDialog?.showModal();
    // The safe choice takes focus, so Enter right after opening never deletes.
    keepButton?.focus();
  }

  function onDeleteDialogClose() {
    if (deleting) return;
    pendingDelete = null;
    deleteProblem = null;
  }

  async function confirmDelete() {
    if (!pendingDelete || deleting) return;
    const { section, entry } = pendingDelete;
    deleting = true;
    deleteProblem = null;
    try {
      const { error, response } = await createApiClient(undefined, memberId).DELETE(
        '/api/v1/profile/entries/{entry_id}',
        {
          params: { path: { entry_id: entry.id }, query: { expected_version: entry.version } }
        }
      );
      if (isPasswordChangeGate(response.status, error)) {
        await goto(resolve('/change-password'));
        return;
      }
      if (isMemberConflict(response.status, error)) {
        deleteProblem = 'member';
        await tick();
        deleteReloadButton?.focus();
        return;
      }
      if (response.status === 409) {
        deleteProblem = 'conflict';
        // Delete Entry is about to disable; move focus to the way forward.
        await tick();
        deleteReloadButton?.focus();
        return;
      }
      if (response.status !== 204 && response.status !== 404) {
        deleteProblem = 'error';
        return;
      }
      await invalidateAll();
      historyRefresh++;
      if (!data.profile && lastProfile) lastProfile = withoutEntry(lastProfile, entry.id);
      deleting = false;
      deleteDialog?.close();
      closeEntryEditorIfOpen(entry.id);
      setStatus(
        section.id,
        response.status === 204 ? 'Entry deleted.' : 'That entry was already deleted.'
      );
      await tick();
      document.getElementById(`add-${section.slug}`)?.focus();
    } catch {
      deleteProblem = 'error';
    } finally {
      deleting = false;
    }
  }

  function closeEntryEditorIfOpen(entryId: string) {
    if (entryEditor?.mode === 'edit' && entryEditor.entryId === entryId) entryEditor = null;
  }

  async function reloadAfterDeleteConflict() {
    deleting = false;
    await invalidateAll();
    deleteDialog?.close();
  }

  $effect(() => {
    const current = profile;
    if (!current || typeof IntersectionObserver === 'undefined') return;

    const ids = ['basics', ...current.sections.map((s) => `section-${s.slug}`)];
    const elements = ids
      .map((id) => document.getElementById(id))
      .filter((el): el is HTMLElement => el !== null);
    if (elements.length === 0) return;

    const observer = new IntersectionObserver(
      (entries) => {
        const visible = entries
          .filter((entry) => entry.isIntersecting)
          .sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top);
        if (visible.length > 0 && visible[0].target.id) {
          activeAnchor = visible[0].target.id;
        }
      },
      { rootMargin: '-80px 0px -65% 0px', threshold: 0 }
    );

    for (const el of elements) {
      observer.observe(el);
    }

    return () => observer.disconnect();
  });

  async function retryLoad() {
    if (retrying) return;
    retrying = true;
    try {
      await invalidateAll();
    } finally {
      retrying = false;
    }
  }

  function formatLocation(basics: ProfileBasics): string {
    const parts = [
      basics.location.address,
      basics.location.city,
      basics.location.region,
      basics.location.postalCode,
      basics.location.countryCode
    ].filter((value): value is string => Boolean(value && value.trim()));
    return parts.join(', ');
  }

  function customText(basics: ProfileBasics, key: string): string {
    const value = basics.custom[key];
    return typeof value === 'string' ? value : '';
  }

  function hasBasicsContent(basics: ProfileBasics): boolean {
    return Boolean(
      basics.name ||
      basics.title ||
      basics.email ||
      basics.phone ||
      formatLocation(basics) ||
      basics.links.length > 0 ||
      basics.summary_variants.length > 0 ||
      customText(basics, 'seeking') ||
      customText(basics, 'monogram')
    );
  }
</script>

<header class="profile-title-bar">
  <h1 id="profile-heading">Master Profile</h1>
  {#if profile}
    <HistoryDrawer {memberId} refreshKey={historyRefresh} onrestored={handleRestored} />
  {/if}
</header>

{#if !profile}
  <section class="panel" aria-labelledby="profile-error-heading">
    <div class="error-box" role="alert" data-testid="profile-error">
      <h2 id="profile-error-heading" class="visually-hidden">Profile load error</h2>
      <p>{data.error}</p>
      {#if data.memberConflict}
        <button type="button" class="button" onclick={() => window.location.reload()}>
          Reload
        </button>
      {:else}
        <button type="button" class="button" onclick={retryLoad} disabled={retrying}>
          {retrying ? 'Loading' : 'Try Again'}
        </button>
      {/if}
    </div>
  </section>
{:else}
  {@const basics = profile.basics}
  {@const sections = profile.sections}

  {#if refreshError}
    <div class="refresh-error" role="alert" data-testid="profile-refresh-error">
      <p>
        Could not refresh your profile, so this page may be out of date. Anything you were typing is
        still here.
      </p>
      <button type="button" class="button" onclick={retryLoad} disabled={retrying}>
        {retrying ? 'Loading' : 'Try Again'}
      </button>
    </div>
  {/if}

  <nav class="mobile-section-nav" aria-label="Profile sections (mobile)">
    <a
      class="section-tab"
      href="#basics"
      aria-current={activeAnchor === 'basics' ? 'location' : undefined}
      onclick={() => (activeAnchor = 'basics')}
    >
      Basics
    </a>
    {#each sections as section (section.id)}
      {@const anchorId = `section-${section.slug}`}
      <a
        class="section-tab"
        href={`#${anchorId}`}
        aria-current={activeAnchor === anchorId ? 'location' : undefined}
        onclick={() => (activeAnchor = anchorId)}
      >
        {section.title}
      </a>
    {/each}
  </nav>

  <div class="profile-layout">
    <aside class="section-index">
      <nav aria-label="Profile sections" class="section-index-nav">
        <a
          class="section-index-link"
          href="#basics"
          aria-current={activeAnchor === 'basics' ? 'location' : undefined}
          onclick={() => (activeAnchor = 'basics')}
        >
          <span>Basics</span>
        </a>
        {#each sections as section (section.id)}
          {@const anchorId = `section-${section.slug}`}
          <a
            class="section-index-link"
            href={`#${anchorId}`}
            aria-current={activeAnchor === anchorId ? 'location' : undefined}
            onclick={() => (activeAnchor = anchorId)}
          >
            <span>{section.title}</span>
            <span class="section-count">{section.entries.length}</span>
          </a>
        {/each}
      </nav>
    </aside>

    <div class="profile-cards">
      <section
        id="basics"
        class="panel profile-card"
        aria-labelledby="basics-heading"
        data-testid="profile-basics"
      >
        <div class="card-header">
          <h2 id="basics-heading">Basics</h2>
          <div class="card-header-actions">
            <span class="meta-badge" data-testid="basics-version">v{basics.version}</span>
            {#if !editingBasics}
              <button
                type="button"
                class="button button--quiet"
                bind:this={editButton}
                onclick={startEditing}
              >
                Edit Basics
              </button>
            {/if}
          </div>
        </div>

        <p
          class="save-status"
          class:save-status--shown={basicsStatus !== ''}
          role="status"
          data-testid="basics-status"
        >
          {basicsStatus}
        </p>

        {#if editingBasics}
          {#key restoreEpoch}
            <BasicsForm
              {basics}
              {memberId}
              onSaved={handleBasicsSaved}
              onCancel={() => stopEditing('')}
              onReloadLatest={() => invalidateAll()}
            />
          {/key}
        {:else if hasBasicsContent(basics)}
          <dl class="meta-list">
            {#if basics.name}
              <dt>Name</dt>
              <dd>{basics.name}</dd>
            {/if}
            {#if basics.title}
              <dt>Headline</dt>
              <dd>{basics.title}</dd>
            {/if}
            {#if basics.email}
              <dt>Email</dt>
              <dd>{basics.email}</dd>
            {/if}
            {#if basics.phone}
              <dt>Phone</dt>
              <dd class="tabular">{basics.phone}</dd>
            {/if}
            {#if formatLocation(basics)}
              <dt>Location</dt>
              <dd>{formatLocation(basics)}</dd>
            {/if}
            {#if basics.links.length > 0}
              <dt>Links</dt>
              <dd>
                <ul class="basics-links">
                  {#each basics.links as link, i (i)}
                    <li>{link.label}: <span class="code-value">{link.url}</span></li>
                  {/each}
                </ul>
              </dd>
            {/if}
            {#if basics.summary_variants.length > 0}
              <dt>Introductions</dt>
              <dd>
                <ul class="basics-introductions">
                  {#each basics.summary_variants as variant (variant.id)}
                    <li data-testid="basics-introduction">
                      <p class="introduction-name">{variant.name}</p>
                      {#if variant.headline}
                        <p class="introduction-tagline">{variant.headline}</p>
                      {/if}
                      <p class="summary-text" data-testid="basics-summary">{variant.summary}</p>
                    </li>
                  {/each}
                </ul>
              </dd>
            {/if}
            {#if customText(basics, 'seeking')}
              <dt>Seeking</dt>
              <dd>{customText(basics, 'seeking')}</dd>
            {/if}
            {#if customText(basics, 'monogram')}
              <dt>Monogram</dt>
              <dd>{customText(basics, 'monogram')}</dd>
            {/if}
          </dl>
        {:else}
          <p class="empty-copy" data-testid="basics-empty">
            No contact details saved yet. Use Edit Basics to add your name, headline, email,
            location, links and summary.
          </p>
        {/if}
      </section>

      <p class="visually-hidden" role="status" data-testid="reorder-status">
        {reorderAnnouncement}
      </p>

      {#each sections as section, sectionIndex (section.id)}
        {@const definition = definitionFor(section.entry_type)}
        {@const addingHere = entryEditor?.mode === 'new' && entryEditor.sectionId === section.id}
        {@const isSkill = section.entry_type === 'skill'}
        <section
          id={`section-${section.slug}`}
          class="panel profile-card"
          aria-labelledby={`heading-${section.slug}`}
          data-testid="profile-section"
          data-section-slug={section.slug}
        >
          <div class="card-header card-header--section">
            <div class="card-title">
              <h2 id={`heading-${section.slug}`}>{section.title}</h2>
              <p class="section-meta">
                {section.entries.length}
                {section.entries.length === 1 ? 'entry' : 'entries'}
                {#if section.is_hidden}
                  · <span data-testid="section-hidden">Hidden</span>
                {/if}
              </p>
            </div>
            {#key restoreEpoch}
              <SectionControls
                {section}
                {memberId}
                deleteDisabled={entryEditor?.sectionId === section.id}
                onSaved={handleSectionSaved}
                onDeleted={(status) => handleSectionDeleted(section, status)}
                onReload={() => reloadSections(section)}
              >
                {#snippet moves()}
                  <ReorderButtons
                    menu
                    rowId={section.id}
                    label={`section ${section.title}`}
                    canMoveUp={sectionIndex > 0}
                    canMoveDown={sectionIndex < sections.length - 1}
                    saving={reordering}
                    onMove={(direction) => moveSection(section, direction)}
                  />
                {/snippet}
                {#snippet add()}
                  {#if definition && !addingHere}
                    <button
                      type="button"
                      class="button button--quiet section-add"
                      id={`add-${section.slug}`}
                      onclick={() => openNewEntry(section)}
                      disabled={entryEditor !== null}
                      aria-label={`Add ${section.title} entry`}
                    >
                      <svg
                        class="button-icon"
                        viewBox="0 0 20 20"
                        aria-hidden="true"
                        focusable="false"
                      >
                        <path d="M10 4.5v11M4.5 10h11" />
                      </svg>
                      Add Entry
                    </button>
                  {/if}
                {/snippet}
              </SectionControls>
            {/key}
          </div>

          <p
            class="save-status"
            class:save-status--shown={(sectionStatus[section.id] ?? '') !== ''}
            role="status"
            data-testid="section-status"
          >
            {sectionStatus[section.id] ?? ''}
          </p>

          {#if reorderNotice?.sectionId === section.id}
            <div
              class={`notice ${reorderNotice.kind === 'failed' ? 'notice--error' : 'notice--warning'} reorder-notice`}
              role="alert"
              tabindex="-1"
              bind:this={reorderNoticeBox}
              data-testid="reorder-problem"
            >
              <svg class="notice-icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
                <path d="M10 3.5 2.5 16.5h15L10 3.5Z" />
                <path d="M10 8.5v3.5" />
                <path d="M10 14.25v.01" />
              </svg>
              <div class="notice-body">
                <p>{reorderNotice.message}</p>
              </div>
              {#if reorderNotice.kind === 'member'}
                <button
                  type="button"
                  class="button notice-action"
                  onclick={() => window.location.reload()}
                >
                  Reload
                </button>
              {:else if reorderNotice.kind === 'stale'}
                <button type="button" class="button notice-action" onclick={reloadAfterReorder}>
                  Reload Latest
                </button>
              {/if}
            </div>
          {/if}

          {#if addingHere && definition}
            <div class="entry-editor" data-editor={`new-${section.slug}`}>
              {#key restoreEpoch}
                <DefinitionForm
                  {definition}
                  {memberId}
                  sectionId={section.id}
                  sectionTitle={section.title}
                  idPrefix={`new-${section.slug}`}
                  onSaved={(saved) => handleEntrySaved(section, saved, true)}
                  onCancel={() => closeEntryEditor(section, '', `add-${section.slug}`)}
                  onReloadLatest={() => reloadForEditor(section)}
                />
              {/key}
            </div>
          {/if}

          {#if displayRows(section).length === 0}
            {#if !addingHere}
              <p class="empty-copy">
                No entries in {section.title} yet. Use Add Entry to record one.
              </p>
            {/if}
          {:else}
            <ul class="entry-list">
              {#each displayRows(section) as entry (entry.id)}
                {@const summary = entrySummary(entry.data)}
                {@const tags = entryTags(entry.data)}
                {@const highlights = entryHighlights(entry.data)}
                {@const editingThis =
                  entryEditor?.mode === 'edit' && entryEditor.entryId === entry.id}
                <li class="entry-row" data-testid="entry-row" data-entry-id={entry.id}>
                  {#if editingThis && definition}
                    <div class="entry-editor" data-editor={`entry-${entry.id}`}>
                      {#key restoreEpoch}
                        <DefinitionForm
                          {definition}
                          {memberId}
                          sectionId={section.id}
                          sectionTitle={section.title}
                          entry={editedEntry}
                          idPrefix={`entry-${entry.id}`}
                          onSaved={(saved) => handleEntrySaved(section, saved, false)}
                          onCancel={() => closeEntryEditor(section, '', `edit-${entry.id}`)}
                          onReloadLatest={() => reloadForEditor(section)}
                        />
                      {/key}
                    </div>
                  {:else}
                    {@const dates = formatDateRange(section.entry_type, entry.data)}
                    <div class="entry-head">
                      <div class="entry-heading">
                        <div class="entry-title">
                          <svelte:element this={isSkill ? 'h3' : 'span'} class="entry-name">
                            {entryHeading(entry.data)}
                          </svelte:element>
                          {#if isSkill && entryLevel(entry.data)}
                            <span class="entry-level" data-testid="entry-level">
                              {entryLevel(entry.data)}
                            </span>
                          {/if}
                          {#if isSkill && entry.is_featured}
                            <span class="flag-badge" data-testid="entry-featured">Featured</span>
                          {/if}
                          {#if displayFlag(section.entry_type) === 'compact' && entry.display_style === 'compact'}
                            <span class="flag-badge" data-testid="entry-compact">Compact</span>
                          {/if}
                          <span class="meta-badge" data-testid="entry-version">
                            v{entry.version}
                          </span>
                        </div>
                        {#if entrySubtitle(entry.data)}
                          <p class="entry-subtitle">{entrySubtitle(entry.data)}</p>
                        {/if}
                      </div>
                      {#if dates}
                        <p class="entry-dates" data-testid="entry-dates">{dates}</p>
                      {/if}
                      <div class="entry-actions">
                        <ReorderButtons
                          rowId={entry.id}
                          label={entryHeading(entry.data)}
                          canMoveUp={entryEditor?.sectionId !== section.id &&
                            entryNeighbour(section, entry, 'up') !== undefined}
                          canMoveDown={entryEditor?.sectionId !== section.id &&
                            entryNeighbour(section, entry, 'down') !== undefined}
                          saving={reordering}
                          onMove={(direction) => moveEntry(section, entry, direction)}
                        />
                        {#if definition}
                          <button
                            type="button"
                            class="button button--ghost button--compact"
                            id={`edit-${entry.id}`}
                            onclick={() => openEditEntry(section, entry)}
                            disabled={entryEditor !== null}
                            aria-label={`Edit ${entryHeading(entry.data)}`}
                          >
                            <svg
                              class="button-icon"
                              viewBox="0 0 20 20"
                              aria-hidden="true"
                              focusable="false"
                            >
                              <path d="M12.5 4.5l3 3L7 16H4v-3l8.5-8.5Z" />
                            </svg>
                            Edit
                          </button>
                        {/if}
                        <button
                          type="button"
                          class="button button--ghost button--compact button--danger"
                          onclick={() => askDelete(section, entry)}
                          aria-label={`Delete ${entryHeading(entry.data)}`}
                        >
                          <svg
                            class="button-icon"
                            viewBox="0 0 20 20"
                            aria-hidden="true"
                            focusable="false"
                          >
                            <path d="M4.5 6h11M8 6V4.5h4V6M6 6l.75 9.5h6.5L14 6" />
                          </svg>
                          Delete
                        </button>
                      </div>
                    </div>
                    {#if summary}
                      <p class="entry-summary">{summary}</p>
                    {/if}
                    {#if tags.length > 0}
                      <ul
                        class="entry-tags"
                        aria-label={isSkill ? `${entryHeading(entry.data)} keywords` : undefined}
                      >
                        {#each tags as tag, i (i)}
                          <li class="entry-tag">{tag}</li>
                        {/each}
                      </ul>
                    {/if}
                    {#if highlights.length > 0}
                      <ul class="entry-highlights">
                        {#each highlights as highlight, i (highlight.id || i)}
                          <li>{highlight.text}</li>
                        {/each}
                      </ul>
                    {/if}
                  {/if}
                </li>
              {/each}
            </ul>
          {/if}
        </section>
      {/each}

      <div class="add-section">
        <p
          class="save-status"
          class:save-status--shown={sectionListStatus !== ''}
          role="status"
          data-testid="section-list-status"
        >
          {sectionListStatus}
        </p>
        {#if addingSection}
          <section class="panel profile-card" aria-labelledby="profile_new_section_heading">
            <div class="card-header">
              <h2 id="profile_new_section_heading">New Section</h2>
            </div>
            <SectionTitleForm
              {memberId}
              idPrefix="profile_new_section"
              onSaved={handleSectionAdded}
              onCancel={stopAddingSection}
            />
          </section>
        {:else}
          <button
            type="button"
            class="button add-section-button"
            bind:this={addSectionButton}
            onclick={startAddingSection}
          >
            <svg class="button-icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
              <path d="M10 4.5v11M4.5 10h11" />
            </svg>
            Add Section
          </button>
        {/if}
      </div>
    </div>
  </div>

  <dialog
    class="confirm-dialog profile-confirm"
    bind:this={deleteDialog}
    aria-labelledby="delete-entry-title"
    aria-describedby="delete-entry-body"
    onclose={onDeleteDialogClose}
    oncancel={(event) => {
      if (deleting) event.preventDefault();
    }}
    data-testid="delete-dialog"
  >
    {#if pendingDelete}
      <h2 id="delete-entry-title" class="confirm-title">Delete this entry?</h2>
      <p id="delete-entry-body" class="confirm-body">
        {entryHeading(pendingDelete.entry.data)} will be removed from {pendingDelete.section.title}.
        Earlier profile revisions keep their copy.
      </p>
      {#if deleteProblem === 'conflict'}
        <div class="confirm-notice confirm-notice--warning" role="alert">
          <p>This entry changed elsewhere. Reload to continue.</p>
          <button
            type="button"
            class="button"
            onclick={reloadAfterDeleteConflict}
            bind:this={deleteReloadButton}
          >
            Reload Latest
          </button>
        </div>
      {:else if deleteProblem === 'member'}
        <div
          class="confirm-notice confirm-notice--warning"
          role="alert"
          data-testid="delete-member-conflict"
        >
          <p>{MEMBER_CONFLICT_NOTICE}</p>
          <button
            type="button"
            class="button"
            onclick={() => window.location.reload()}
            bind:this={deleteReloadButton}
          >
            Reload
          </button>
        </div>
      {:else if deleteProblem === 'error'}
        <p class="confirm-notice confirm-notice--error" role="alert">
          Could not delete this entry. Try again.
        </p>
      {/if}
      <form method="dialog" class="confirm-actions">
        <button
          type="button"
          class="button button--danger-solid"
          onclick={confirmDelete}
          disabled={deleting || deleteProblem === 'conflict' || deleteProblem === 'member'}
        >
          {deleting ? 'Deleting' : 'Delete Entry'}
        </button>
        <button
          value="cancel"
          class="button button--quiet"
          disabled={deleting}
          bind:this={keepButton}
        >
          Keep Entry
        </button>
      </form>
    {/if}
  </dialog>
{/if}

<style>
  .visually-hidden {
    position: absolute;
    width: 1px;
    height: 1px;
    padding: 0;
    margin: -1px;
    overflow: hidden;
    clip: rect(0, 0, 0, 0);
    white-space: nowrap;
    border: 0;
  }

  .profile-title-bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    margin-bottom: var(--space-4);
  }

  .profile-title-bar h1 {
    font-size: 1.375rem;
    font-weight: 600;
    letter-spacing: -0.015em;
  }

  .profile-layout {
    display: grid;
    grid-template-columns: 200px minmax(0, 1fr);
    gap: var(--space-8);
    align-items: start;
  }

  .section-index {
    position: sticky;
    top: 80px;
  }

  .section-index-nav {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  .section-index-link {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    min-height: 36px;
    padding: var(--space-2) var(--space-3);
    border-radius: var(--radius-md);
    color: var(--ink-secondary);
    text-decoration: none;
    font-size: 0.875rem;
    font-weight: 500;
    transition:
      background-color 120ms ease-out,
      color 120ms ease-out;
  }

  .section-index-link:hover {
    background-color: var(--bg-subtle);
    color: var(--ink-primary);
  }

  .section-index-link[aria-current='location'] {
    background-color: var(--accent-soft);
    color: var(--accent);
    font-weight: 600;
  }

  .section-index-link:focus-visible,
  .section-tab:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }

  .section-index-link span:first-child {
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .add-section-button {
    width: 100%;
  }

  .section-count {
    font-size: 0.75rem;
    font-family: var(--font-mono);
    font-variant-numeric: tabular-nums;
    color: inherit;
    opacity: 0.75;
  }

  .mobile-section-nav {
    display: none;
    gap: var(--space-2);
    overflow-x: auto;
    padding: var(--space-1) 0 var(--space-4);
    margin-bottom: var(--space-2);
  }

  .section-tab {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-height: 44px;
    min-width: 44px;
    padding: 0 var(--space-3);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background-color: var(--bg-surface);
    color: var(--ink-secondary);
    text-decoration: none;
    font-size: 0.875rem;
    font-weight: 500;
    white-space: nowrap;
    flex-shrink: 0;
    transition:
      background-color 120ms ease-out,
      border-color 120ms ease-out,
      color 120ms ease-out;
  }

  .section-tab:hover {
    background-color: var(--bg-subtle);
    color: var(--ink-primary);
  }

  .section-tab[aria-current='location'] {
    border-color: var(--accent-soft);
    background-color: var(--accent-soft);
    color: var(--accent);
    font-weight: 600;
  }

  .profile-cards {
    display: flex;
    flex-direction: column;
    gap: var(--space-6);
  }

  .profile-card {
    margin: 0;
    scroll-margin-top: 80px;
  }

  .card-header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    padding-bottom: var(--space-3);
    margin-bottom: var(--space-4);
    border-bottom: 1px solid var(--header-border);
  }

  .card-header h2 {
    min-width: 0;
    overflow-wrap: anywhere;
    margin: 0;
    font-size: 1.125rem;
    font-weight: 600;
    letter-spacing: -0.01em;
    color: var(--ink-primary);
  }

  .card-header--section {
    gap: var(--space-2);
  }

  .card-title {
    flex: 1;
    min-width: 0;
  }

  .section-meta {
    margin: var(--space-1) 0 0;
    font-size: 0.8125rem;
    color: var(--ink-secondary);
  }

  .card-header-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    margin-inline-start: auto;
    gap: var(--space-3);
  }

  .save-status {
    overflow-wrap: anywhere;
    margin: 0;
    max-width: none;
    font-size: 0.875rem;
  }

  .save-status--shown {
    margin-bottom: var(--space-4);
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--status-ok-border);
    border-radius: var(--radius-md);
    background-color: var(--status-ok-bg);
    color: var(--status-ok);
  }

  .summary-text {
    white-space: pre-line;
    max-width: 68ch;
    line-height: 1.55;
  }

  .meta-badge {
    display: inline-flex;
    white-space: nowrap;
    align-items: center;
    padding: 0.125rem var(--space-2);
    border-radius: var(--radius-sm);
    background-color: var(--bg-subtle);
    color: var(--ink-secondary);
    font-size: 0.75rem;
    font-family: var(--font-mono);
    font-variant-numeric: tabular-nums;
  }

  .tabular {
    font-variant-numeric: tabular-nums;
  }

  .empty-copy {
    overflow-wrap: anywhere;
    margin: 0;
    max-width: 62ch;
    font-size: 0.875rem;
    line-height: 1.55;
    color: var(--ink-secondary);
  }

  .basics-introductions {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    overflow-wrap: anywhere;
  }

  .basics-introductions li + li {
    padding-top: var(--space-4);
    border-top: 1px solid var(--header-border);
  }

  .basics-introductions p {
    margin: 0;
  }

  .introduction-tagline {
    color: var(--ink-secondary);
  }

  .introduction-name {
    font-weight: 600;
  }

  .basics-links {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  .entry-list {
    list-style: none;
    margin: 0;
    padding: 0;
  }

  .entry-row {
    padding: var(--space-4) 0;
    border-top: 1px solid var(--header-border);
  }

  .entry-row:first-child {
    padding-top: 0;
    border-top: none;
  }

  .entry-row:last-child {
    padding-bottom: 0;
  }

  /* Heading, a right-aligned date column and the actions share one line, centred on the 44px
     buttons, so dates and actions line up from entry to entry. */
  .entry-head {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto auto;
    grid-template-areas: 'heading dates actions';
    align-items: center;
    column-gap: var(--space-4);
  }

  .entry-heading {
    grid-area: heading;
    min-width: 0;
  }

  .entry-dates {
    grid-area: dates;
    margin: 0;
    font-family: var(--font-mono);
    font-size: 0.8125rem;
    font-variant-numeric: tabular-nums;
    color: var(--ink-secondary);
    text-align: end;
    white-space: nowrap;
  }

  .entry-actions {
    grid-area: actions;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-1);
  }

  .button-icon {
    inline-size: 16px;
    block-size: 16px;
    margin-inline-end: var(--space-2);
    fill: none;
    stroke: currentColor;
    stroke-width: 1.6;
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  .button--ghost {
    border-color: transparent;
    background-color: transparent;
    color: var(--ink-secondary);
  }

  .button--ghost:hover:not(:disabled) {
    border-color: transparent;
    background-color: var(--bg-subtle);
    color: var(--ink-primary);
  }

  .entry-editor {
    margin-bottom: var(--space-4);
  }

  .reorder-notice {
    margin-bottom: var(--space-4);
  }

  .entry-row .entry-editor {
    margin-bottom: 0;
  }

  .button--compact {
    padding-inline: var(--space-3);
  }

  .button--danger,
  .button--danger:hover:not(:disabled) {
    color: var(--status-error);
  }

  .refresh-error {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    margin-bottom: var(--space-4);
    padding: var(--space-3) var(--space-4);
    border: 1px solid var(--status-degraded-border);
    border-radius: var(--radius-md);
    background-color: var(--status-degraded-bg);
    color: var(--status-degraded);
    font-size: 0.875rem;
  }

  .refresh-error p {
    margin: 0;
    max-width: 68ch;
  }

  .entry-title {
    margin: 0;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    font-size: 0.9375rem;
    font-weight: 600;
    color: var(--ink-primary);
  }

  /* Long unbroken titles wrap inside their column instead of covering the dates and actions. */
  .entry-name,
  .entry-level,
  .entry-subtitle,
  .entry-tag {
    min-width: 0;
    overflow-wrap: anywhere;
  }

  /* A skill group's name is a heading that reads like every other entry title. */
  .entry-name {
    font: inherit;
    letter-spacing: normal;
  }

  .entry-level {
    font-weight: 400;
    color: var(--ink-secondary);
  }

  .flag-badge {
    padding: 0.125rem var(--space-2);
    border-radius: 999px;
    background-color: var(--accent-soft);
    color: var(--accent);
    font-size: 0.75rem;
    font-weight: 500;
  }

  .entry-title .meta-badge {
    font-weight: 400;
    font-size: 0.6875rem;
  }

  .entry-subtitle {
    margin: 0.125rem 0 0;
    font-size: 0.8125rem;
    color: var(--ink-secondary);
  }

  .entry-summary {
    margin: var(--space-2) 0 0;
    max-width: 68ch;
    font-size: 0.875rem;
    line-height: 1.55;
    color: var(--ink-primary);
  }

  .entry-tags {
    list-style: none;
    margin: var(--space-2) 0 0;
    padding: 0;
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-1);
  }

  .entry-tag {
    padding: 0.125rem var(--space-2);
    border-radius: var(--radius-sm);
    background-color: var(--bg-subtle);
    color: var(--ink-secondary);
    font-size: 0.75rem;
  }

  .entry-highlights {
    margin: var(--space-2) 0 0;
    padding-left: var(--space-4);
    max-width: 68ch;
    font-size: 0.875rem;
    line-height: 1.55;
    color: var(--ink-primary);
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  @media (max-width: 600px) {
    .card-header--section {
      align-items: flex-start;
    }

    .section-add {
      flex: 0 0 100%;
    }

    .entry-head {
      grid-template-columns: minmax(0, 1fr);
      grid-template-areas: 'heading' 'dates' 'actions';
      row-gap: var(--space-1);
    }

    .entry-dates {
      text-align: start;
    }

    /* Ghost buttons: pull the first label back to the text edge. */
    .entry-actions {
      margin-inline-start: calc(-1 * var(--space-3));
    }
  }

  @media (max-width: 768px) {
    .profile-layout {
      grid-template-columns: minmax(0, 1fr);
    }

    .section-index {
      display: none;
    }

    .mobile-section-nav {
      display: flex;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .section-index-link,
    .section-tab {
      transition: none;
    }
  }
</style>
