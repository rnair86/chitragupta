// Reference reading of resume-content.v1 (freeze) and template-data.v1 (build) rules,
// used only to check that the contract fixtures follow the written rules.
import { readFileSync, writeFileSync } from "node:fs";
import { isDeepStrictEqual } from "node:util";

const dir = process.argv[2]; // docs/contracts/fixtures
const write = process.argv[3] === "--write";
const read = (p) => JSON.parse(readFileSync(`${dir}/${p}`, "utf8"));

const defs = {
  work: ["name:text", "position:text", "employment_type:enum", "location:text", "url:url", "startDate:date", "endDate:date", "summary:longtext", "highlights:highlights"],
  education: ["institution:text", "area:text", "studyType:text", "startDate:date", "endDate:date", "score:text", "courses:list", "highlights:highlights"],
  project: ["name:text", "description:longtext", "url:url", "startDate:date", "endDate:date", "status:enum", "category:text", "keywords:list", "highlights:highlights"],
  skill: ["name:text", "level:text", "keywords:list"],
  certificate: ["name:text", "issuer:text", "date:date", "url:url"],
  award: ["title:text", "awarder:text", "date:date", "summary:longtext"],
  publication: ["name:text", "publisher:text", "releaseDate:date", "url:url", "summary:longtext"],
  volunteer: ["organization:text", "position:text", "url:url", "startDate:date", "endDate:date", "summary:longtext", "highlights:highlights"],
  language: ["language:text", "fluency:text"],
  interest: ["name:text", "keywords:list"],
  generic: ["title:text", "subtitle:text", "organization:text", "startDate:date", "endDate:date", "url:url", "summary:longtext", "highlights:highlights"],
};

function freeze(profile, input, doc) {
  const b = profile.basics;
  const c = input.content;
  const variant = c.summary_variant_id ? b.summary_variants.find((v) => v.id === c.summary_variant_id) : undefined;
  if (c.summary_variant_id && !variant) throw new Error("not_found summary_variant_id");
  const basics = {
    name: b.name, headline: variant?.headline || b.title, email: b.email, phone: b.phone,
    location: b.location, links: b.links, custom: b.custom,
  };
  if (variant) { basics.summary_variant_id = variant.id; basics.summary = variant.summary; }
  const sections = c.sections.map((sel) => {
    const s = profile.sections.find((x) => x.id === sel.section_id);
    if (!s) throw new Error(`not_found ${sel.section_id}`);
    return {
      section_id: s.id, slug: s.slug, title: s.title, entry_type: s.entry_type,
      entries: sel.entries.map((es) => {
        const e = s.entries.find((x) => x.id === es.entry_id);
        if (!e) throw new Error(`not_found ${es.entry_id}`);
        const data = { ...e.data };
        if (es.highlight_ids !== undefined) {
          const hs = es.highlight_ids.map((id) => {
            const h = (e.data.highlights ?? []).find((x) => x.id === id);
            if (!h) throw new Error(`not_found ${id}`);
            return h;
          });
          if (hs.length) data.highlights = hs; else delete data.highlights;
        }
        return { entry_id: e.id, entry_version: e.version, display_style: e.display_style, is_featured: e.is_featured, data };
      }),
    };
  });
  return { content_schema_version: 1, document: { title: doc.title, company: doc.company ?? "", role: doc.role ?? "" }, basics, sections };
}

const orNull = (v) => (v === undefined || v === "" ? null : v);

function templateData(content) {
  const doc = content.document;
  const b = content.basics;
  const loc = {};
  for (const k of ["address", "postalCode", "city", "region", "countryCode"]) loc[k] = orNull(b.location[k]);
  return {
    template_data_version: 1,
    kind: "resume",
    document: { title: doc.title, company: orNull(doc.company), role: orNull(doc.role) },
    basics: {
      name: orNull(b.name), headline: orNull(b.headline), email: orNull(b.email), phone: orNull(b.phone),
      location: loc, links: b.links, summary: orNull(b.summary), custom: b.custom,
    },
    sections: content.sections.map((s) => ({
      slug: s.slug, title: s.title, entry_type: s.entry_type,
      entries: s.entries.map((e) => {
        const fields = {};
        let hasHighlights = false;
        for (const d of defs[s.entry_type]) {
          const [key, kind] = d.split(":");
          if (kind === "highlights") { hasHighlights = true; continue; }
          fields[key] = kind === "list" ? (e.data[key] ?? []) : orNull(e.data[key]);
        }
        const out = { display_style: e.display_style, is_featured: e.is_featured, fields };
        out.highlights = hasHighlights ? (e.data.highlights ?? []).map((h) => h.text) : [];
        out.custom = e.data.custom ?? {};
        return out;
      }),
    })),
  };
}

const profile = read("profile.json");
const createInput = read("save_resume/create.json");
// Append omits title, company and role, so the document keeps the values from create.
const head = { title: createInput.title, company: createInput.company, role: createInput.role };
const create = freeze(profile, createInput, head);
const append = freeze(profile, read("save_resume/append.json"), head);
const data = templateData(append);

let failed = false;
const check = (name, got, path) => {
  if (write) { writeFileSync(`${dir}/${path}`, JSON.stringify(got, null, 2) + "\n"); console.log(`wrote ${path}`); return; }
  const want = read(path);
  const ok = isDeepStrictEqual(got, want);
  console.log(`${ok ? "PASS" : "FAIL"} ${name} matches ${path}`);
  if (!ok) { failed = true; console.log(JSON.stringify(got, null, 2)); }
};
check("freeze(create)", create, "resume-content.v1/create.json");
check("freeze(append)", append, "resume-content.v1/append.json");
check("templateData(append)", data, "template-data.v1/data.json");
process.exit(failed ? 1 : 0);
