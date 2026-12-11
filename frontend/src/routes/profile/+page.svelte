<script lang="ts">
  import { invalidateAll } from '$app/navigation';
  import type { ProfileBasics, ProfileEntry } from '#lib/api/client.ts';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();
  let retrying = $state(false);
  let activeAnchor = $state('basics');

  $effect(() => {
    const profile = data.profile;
    if (!profile || typeof IntersectionObserver === 'undefined') return;

    const ids = ['basics', ...profile.sections.map((s) => `section-${s.slug}`)];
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

  function hasBasicsContent(basics: ProfileBasics): boolean {
    return Boolean(
      basics.name ||
      basics.title ||
      basics.email ||
      basics.phone ||
      formatLocation(basics) ||
      basics.links.length > 0
    );
  }

  function entryHeading(entry: ProfileEntry): string {
    for (const key of ['position', 'name', 'institution', 'title', 'organization', 'language']) {
      const value = entry.data[key];
      if (typeof value === 'string' && value.trim()) {
        return value;
      }
    }
    return 'Untitled entry';
  }

  function entrySubtitle(entry: ProfileEntry): string {
    const parts: string[] = [];
    const heading = entryHeading(entry);
    for (const key of ['name', 'area', 'issuer', 'awarder', 'publisher', 'fluency', 'subtitle']) {
      const value = entry.data[key];
      if (typeof value === 'string' && value.trim() && value !== heading) {
        parts.push(value);
        break;
      }
    }
    const start =
      typeof entry.data.startDate === 'string'
        ? entry.data.startDate
        : typeof entry.data.date === 'string'
          ? entry.data.date
          : typeof entry.data.releaseDate === 'string'
            ? entry.data.releaseDate
            : '';
    const end = typeof entry.data.endDate === 'string' ? entry.data.endDate : '';
    if (start && end) {
      parts.push(`${start} - ${end}`);
    } else if (start) {
      parts.push(start);
    }
    return parts.join(' · ');
  }

  function entrySummary(entry: ProfileEntry): string {
    for (const key of ['summary', 'description']) {
      const value = entry.data[key];
      if (typeof value === 'string' && value.trim()) {
        return value;
      }
    }
    return '';
  }

  function entryTags(entry: ProfileEntry): string[] {
    for (const key of ['keywords', 'courses']) {
      const value = entry.data[key];
      if (Array.isArray(value)) {
        return value.filter(
          (item): item is string => typeof item === 'string' && item.trim() !== ''
        );
      }
    }
    return [];
  }

  function entryHighlights(entry: ProfileEntry): { id: string; text: string }[] {
    const value = entry.data.highlights;
    if (!Array.isArray(value)) return [];
    const out: { id: string; text: string }[] = [];
    for (const item of value) {
      if (item && typeof item === 'object') {
        const rec = item as Record<string, unknown>;
        if (typeof rec.text === 'string' && rec.text.trim()) {
          out.push({ id: typeof rec.id === 'string' ? rec.id : '', text: rec.text });
        }
      }
    }
    return out;
  }
</script>

<section class="page-header" aria-labelledby="profile-heading">
  <h1 id="profile-heading">Master Profile</h1>
  <p class="lead">
    Your career record is organized into Basics and standard sections. Tailored resumes draw from
    this profile.
  </p>
</section>

{#if data.error}
  <section class="panel" aria-labelledby="profile-error-heading">
    <div class="error-box" role="alert" data-testid="profile-error">
      <h2 id="profile-error-heading" class="visually-hidden">Profile load error</h2>
      <p>{data.error}</p>
      <button type="button" class="button" onclick={retryLoad} disabled={retrying}>
        {retrying ? 'Loading' : 'Try Again'}
      </button>
    </div>
  </section>
{:else if data.profile}
  {@const basics = data.profile.basics}
  {@const sections = data.profile.sections}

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
          <span class="meta-badge" data-testid="basics-version">v{basics.version}</span>
        </div>

        {#if hasBasicsContent(basics)}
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
          </dl>
        {:else}
          <p class="empty-copy" data-testid="basics-empty">
            No contact details saved yet. Your name, headline, email, location, and links will
            appear here once saved.
          </p>
        {/if}
      </section>

      {#each sections as section (section.id)}
        <section
          id={`section-${section.slug}`}
          class="panel profile-card"
          aria-labelledby={`heading-${section.slug}`}
          data-testid="profile-section"
          data-section-slug={section.slug}
        >
          <div class="card-header">
            <h2 id={`heading-${section.slug}`}>{section.title}</h2>
            <span class="meta-badge">
              {section.entries.length}
              {section.entries.length === 1 ? 'entry' : 'entries'}
            </span>
          </div>

          {#if section.entries.length === 0}
            <p class="empty-copy">
              No entries in {section.title} yet. Entries you add will appear in this section.
            </p>
          {:else}
            <ul class="entry-list">
              {#each section.entries as entry (entry.id)}
                {@const summary = entrySummary(entry)}
                {@const tags = entryTags(entry)}
                {@const highlights = entryHighlights(entry)}
                <li class="entry-row">
                  <p class="entry-title">{entryHeading(entry)}</p>
                  {#if entrySubtitle(entry)}
                    <p class="entry-subtitle">{entrySubtitle(entry)}</p>
                  {/if}
                  {#if summary}
                    <p class="entry-summary">{summary}</p>
                  {/if}
                  {#if tags.length > 0}
                    <ul class="entry-tags">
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
                </li>
              {/each}
            </ul>
          {/if}
        </section>
      {/each}
    </div>
  </div>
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

  .profile-layout {
    display: grid;
    grid-template-columns: 200px minmax(0, 1fr);
    gap: var(--space-8);
    align-items: start;
  }

  .section-index {
    position: sticky;
    top: var(--space-6);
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
    margin-bottom: 0;
    scroll-margin-top: var(--space-6);
  }

  .card-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    padding-bottom: var(--space-3);
    margin-bottom: var(--space-4);
    border-bottom: 1px solid var(--header-border);
  }

  .card-header h2 {
    margin: 0;
    font-size: 1.125rem;
    font-weight: 600;
    letter-spacing: -0.01em;
    color: var(--ink-primary);
  }

  .meta-badge {
    display: inline-flex;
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
    margin: 0;
    max-width: 62ch;
    font-size: 0.875rem;
    line-height: 1.55;
    color: var(--ink-secondary);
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

  .entry-title {
    margin: 0;
    font-size: 0.9375rem;
    font-weight: 600;
    color: var(--ink-primary);
  }

  .entry-subtitle {
    margin: var(--space-1) 0 0;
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

  @media (max-width: 768px) {
    .profile-layout {
      grid-template-columns: 1fr;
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
