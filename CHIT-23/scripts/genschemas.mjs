// Writes resume-content.v1 and template-data.v1 data schemas from the entry-type field definitions.
import { writeFileSync } from "node:fs";

const dir = process.argv[2]; // docs/contracts/schemas
const defs = {
  work: ["name:text:r", "position:text:r", "employment_type:enum", "location:text", "url:url", "startDate:date:r", "endDate:date", "summary:longtext", "highlights:highlights"],
  education: ["institution:text:r", "area:text", "studyType:text", "startDate:date", "endDate:date", "score:text", "courses:list", "highlights:highlights"],
  project: ["name:text:r", "description:longtext", "url:url", "startDate:date", "endDate:date", "status:enum", "category:text", "keywords:list", "highlights:highlights"],
  skill: ["name:text:r", "level:text", "keywords:list"],
  certificate: ["name:text:r", "issuer:text", "date:date", "url:url"],
  award: ["title:text:r", "awarder:text", "date:date", "summary:longtext"],
  publication: ["name:text:r", "publisher:text", "releaseDate:date", "url:url", "summary:longtext"],
  volunteer: ["organization:text:r", "position:text", "url:url", "startDate:date", "endDate:date", "summary:longtext", "highlights:highlights"],
  language: ["language:text:r", "fluency:text"],
  interest: ["name:text:r", "keywords:list"],
  generic: ["title:text:r", "subtitle:text", "organization:text", "startDate:date", "endDate:date", "url:url", "summary:longtext", "highlights:highlights"],
};
const enums = {
  employment_type: ["full_time", "part_time", "contract", "internship", "freelance", "career_break", "other"],
  status: ["active", "coming_soon", "archived"],
};
const parse = (t) => defs[t].map((d) => { const [key, kind, r] = d.split(":"); return { key, kind, required: r === "r" }; });
const uuid = { $ref: "#/$defs/uuid" };
const uuidDef = { type: "string", pattern: "^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$" };
const date = { type: "string", pattern: "^[0-9]{4}(-[0-9]{2}(-[0-9]{2})?)?$" };

// Stored value schema (resume-content.v1): empty values are omitted, never null.
function storedValue(f) {
  switch (f.kind) {
    case "date": return { ...date };
    case "enum": return { type: "string", enum: enums[f.key] };
    case "list": return { type: "array", minItems: 1, items: { type: "string", minLength: 1 } };
    case "highlights": return {
      type: "array", minItems: 1,
      items: { type: "object", additionalProperties: false, required: ["id", "text"], properties: { id: uuid, text: { type: "string", minLength: 1 } } },
    };
    default: return { type: "string", minLength: 1 };
  }
}
// Template value schema (template-data.v1): every key present, null when absent, [] for an empty list.
function templateValue(f) {
  if (f.required) return f.kind === "date" ? { ...date } : { type: "string", minLength: 1 };
  switch (f.kind) {
    case "date": return { anyOf: [{ ...date }, { type: "null" }] };
    case "enum": return { anyOf: [{ type: "string", enum: enums[f.key] }, { type: "null" }] };
    case "list": return { type: "array", items: { type: "string", minLength: 1 } };
    default: return { anyOf: [{ type: "string", minLength: 1 }, { type: "null" }] };
  }
}

const overrides = {
  description: "Phase 10. Absent until then. The override inputs as saved, so the editor can tell overridden values from profile values.",
  type: "object",
  additionalProperties: false,
  properties: {
    display_style: { type: "string", enum: ["full", "compact"] },
    is_featured: { type: "boolean" },
    fields: { type: "object", additionalProperties: { type: "string" } },
    highlights: {
      type: "array",
      items: { type: "object", additionalProperties: false, required: ["id", "text"], properties: { id: uuid, text: { type: "string", minLength: 1 } } },
    },
  },
};

const contentSections = Object.keys(defs).map((t) => {
  const fs = parse(t);
  const props = Object.fromEntries(fs.map((f) => [f.key, storedValue(f)]));
  props.custom = { type: "object" };
  return {
    type: "object",
    additionalProperties: false,
    required: ["section_id", "slug", "title", "entry_type", "entries"],
    properties: {
      section_id: uuid,
      slug: { type: "string", minLength: 1 },
      title: { type: "string", minLength: 1 },
      entry_type: { const: t },
      overrides: {
        description: "Phase 10. Absent until then.",
        type: "object", additionalProperties: false, properties: { title: { type: "string", minLength: 1 } },
      },
      entries: {
        type: "array",
        items: {
          type: "object",
          additionalProperties: false,
          required: ["entry_id", "entry_version", "display_style", "is_featured", "data"],
          properties: {
            entry_id: uuid,
            entry_version: { type: "integer", minimum: 1 },
            display_style: { type: "string", enum: ["full", "compact"] },
            is_featured: { type: "boolean" },
            overrides,
            data: { type: "object", additionalProperties: false, required: fs.filter((f) => f.required).map((f) => f.key), properties: props },
          },
        },
      },
    },
  };
});

const content = {
  $schema: "https://json-schema.org/draft/2020-12/schema",
  $id: "resume-content.v1.schema.json",
  title: "Stored resume content_json (content_schema_version 1)",
  description: "Generated from the entry-type field definitions (design §6.2). Canonical bytes and freezing rules are in resume-content.v1.md.",
  type: "object",
  additionalProperties: false,
  required: ["content_schema_version", "document", "basics", "sections"],
  properties: {
    content_schema_version: { type: "integer", const: 1 },
    document: {
      description: "The document title, company and role as of this revision.",
      type: "object", additionalProperties: false, required: ["title", "company", "role"],
      properties: { title: { type: "string", minLength: 1 }, company: { type: "string" }, role: { type: "string" } },
    },
    basics: {
      type: "object",
      additionalProperties: false,
      required: ["name", "headline", "email", "phone", "location", "links", "custom"],
      properties: {
        name: { type: "string" },
        headline: { type: "string" },
        email: { type: "string" },
        phone: { type: "string" },
        location: {
          type: "object", additionalProperties: false,
          properties: Object.fromEntries(["address", "postalCode", "city", "region", "countryCode"].map((k) => [k, { type: "string", minLength: 1 }])),
        },
        links: {
          type: "array",
          items: { type: "object", additionalProperties: false, required: ["label", "url"], properties: { label: { type: "string" }, url: { type: "string" } } },
        },
        custom: { type: "object" },
        summary_variant_id: uuid,
        summary: { type: "string", minLength: 1 },
        overrides: {
          description: "Phase 10. Absent until then.",
          type: "object", additionalProperties: false,
          properties: { headline: { type: "string" }, summary: { type: "string" } },
        },
      },
    },
    sections: { type: "array", items: { oneOf: contentSections } },
  },
  $defs: { uuid: uuidDef },
};

const nullableString = { anyOf: [{ type: "string", minLength: 1 }, { type: "null" }] };
const dataSections = Object.keys(defs).map((t) => {
  const fs = parse(t).filter((f) => f.kind !== "highlights");
  return {
    type: "object",
    additionalProperties: false,
    required: ["slug", "title", "entry_type", "entries"],
    properties: {
      slug: { type: "string", minLength: 1 },
      title: { type: "string", minLength: 1 },
      entry_type: { const: t },
      entries: {
        type: "array",
        items: {
          type: "object",
          additionalProperties: false,
          required: ["display_style", "is_featured", "fields", "highlights", "custom"],
          properties: {
            display_style: { type: "string", enum: ["full", "compact"] },
            is_featured: { type: "boolean" },
            fields: {
              type: "object", additionalProperties: false,
              required: fs.map((f) => f.key),
              properties: Object.fromEntries(fs.map((f) => [f.key, templateValue(f)])),
            },
            highlights: parse(t).some((f) => f.kind === "highlights")
              ? { type: "array", items: { type: "string", minLength: 1 } }
              : { type: "array", maxItems: 0 },
            custom: { type: "object" },
          },
        },
      },
    },
  };
});

const data = {
  $schema: "https://json-schema.org/draft/2020-12/schema",
  $id: "template-data.v1.data.schema.json",
  title: "data.json for resume templates (template_data_version 1)",
  description: "Generated from the entry-type field definitions (design §6.2). Build rules are in template-data.v1.md.",
  type: "object",
  additionalProperties: false,
  required: ["template_data_version", "kind", "document", "basics", "sections"],
  properties: {
    template_data_version: { type: "integer", const: 1 },
    kind: { const: "resume" },
    document: {
      type: "object", additionalProperties: false, required: ["title", "company", "role"],
      properties: { title: { type: "string", minLength: 1 }, company: nullableString, role: nullableString },
    },
    basics: {
      type: "object",
      additionalProperties: false,
      required: ["name", "headline", "email", "phone", "location", "links", "summary", "custom"],
      properties: {
        name: nullableString,
        headline: nullableString,
        email: nullableString,
        phone: nullableString,
        location: {
          type: "object", additionalProperties: false,
          required: ["address", "postalCode", "city", "region", "countryCode"],
          properties: Object.fromEntries(["address", "postalCode", "city", "region", "countryCode"].map((k) => [k, nullableString])),
        },
        links: {
          type: "array",
          items: { type: "object", additionalProperties: false, required: ["label", "url"], properties: { label: { type: "string", minLength: 1 }, url: { type: "string", minLength: 1 } } },
        },
        summary: nullableString,
        custom: { type: "object" },
      },
    },
    sections: { type: "array", items: { oneOf: dataSections } },
  },
};

writeFileSync(`${dir}/resume-content.v1.schema.json`, JSON.stringify(content, null, 2) + "\n");
writeFileSync(`${dir}/template-data.v1.data.schema.json`, JSON.stringify(data, null, 2) + "\n");
console.log("wrote 2 schemas");
