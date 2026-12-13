// resume-classic: a single-column resume (template-data.v1).
// Every value from data.json is printed as text. Nothing here turns it into markup or code.

#let data = json("data.json")
#let theme = json("theme.json")
#let basics = data.basics

#let accent = rgb(theme.colors.accent)
#let heading-font = theme.fonts.heading
#let margins = theme.page.margins_mm

#set document(
  title: data.document.title,
  author: if basics.name == none { () } else { basics.name },
)
#set page(
  paper: theme.page.paper,
  margin: (
    top: margins.top * 1mm,
    right: margins.right * 1mm,
    bottom: margins.bottom * 1mm,
    left: margins.left * 1mm,
  ),
)
#set text(font: theme.fonts.body, size: theme.fonts.size_pt * 1pt, fill: rgb(theme.colors.text), lang: "en")
#set par(leading: 0.55em, spacing: 0.7em, justify: false)
#set list(indent: 0.2em, body-indent: 0.6em, spacing: 0.55em, marker: text(fill: accent)[•])

// Heading sizes are absolute: a relative size would compound with Typst's own heading scale.
#let body-size = theme.fonts.size_pt * 1pt
#show heading: set text(font: heading-font, size: body-size, hyphenate: false)
#show heading.where(level: 1): it => block(
  above: 1.4em,
  below: 0.8em,
  sticky: true,
  width: 100%,
  inset: (bottom: 0.35em),
  stroke: (bottom: 0.6pt + accent),
  text(size: body-size * 1.1, fill: accent, tracking: 0.08em, upper(it.body)),
)
#show heading.where(level: 2): set block(above: 1em, below: 0.6em)
#show heading.where(level: 3): set block(above: 0.8em, below: 0.6em)

// ---- Values ----

#let months = ("Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec")

// "2022-03" prints as "Mar 2022". A value that is not an ISO date prints as it is.
#let date(value, with-day: true) = {
  if value == none { return none }
  let m = value.match(regex("^(\d{4})(?:-(\d{2})(?:-(\d{2}))?)?$"))
  if m == none { return value }
  let (year, month, day) = m.captures
  if month == none { return year }
  let number = int(month)
  if number < 1 or number > 12 { return value }
  let name = months.at(number - 1)
  if day == none or not with-day { name + " " + year } else { name + " " + str(int(day)) + ", " + year }
}

#let span(start, end, ongoing: false) = {
  // Ranges read by month, whatever precision was stored.
  let from = date(start, with-day: false)
  let to = date(end, with-day: false)
  if from == none { return to }
  if to == none { return if ongoing { from + " – Present" } else { from } }
  if from == to { from } else { from + " – " + to }
}

#let present(values) = values.filter(v => v != none)

#let joined(values, sep) = {
  let kept = present(values)
  if kept.len() == 0 { none } else { kept.join(sep) }
}

#let employment = (
  part_time: "Part-time",
  contract: "Contract",
  internship: "Internship",
  freelance: "Freelance",
  career_break: "Career break",
)
#let statuses = (active: "Active", coming_soon: "Coming soon", archived: "Archived")
#let label-of(labels, value) = if value == none { none } else { labels.at(value, default: value) }

// Full-time and "other" add nothing to a resume line.
#let employment-label(value) = if value in (none, "full_time", "other") { none } else { label-of(employment, value) }

#let linked(value, body) = if value == none { body } else { link(value, body) }

// Longtext keeps its line breaks; a blank line starts a new paragraph.
#let paragraphs(value) = {
  if value == none { return }
  for part in value.split("\n\n") {
    if part.trim() != "" { par(part.trim("\n").split("\n").join(linebreak())) }
  }
}

// ---- Entries ----

// Reduces an entry of any type to the parts the two layouts print.
#let describe(type, f) = {
  let entry = (title: none, subtitle: none, dates: none, url: none, meta: (), summary: none, lines: ())
  if type == "work" {
    entry.title = f.position
    entry.subtitle = f.name
    entry.dates = span(f.startDate, f.endDate, ongoing: true)
    entry.url = f.url
    entry.meta = (f.location, employment-label(f.employment_type))
    entry.summary = f.summary
  } else if type == "education" {
    let degree = joined((f.studyType, f.area), ", ")
    entry.title = if degree == none { f.institution } else { degree }
    entry.subtitle = if degree == none { none } else { f.institution }
    entry.dates = span(f.startDate, f.endDate)
    entry.meta = (if f.score == none { none } else { "Score: " + f.score },)
    entry.lines = (if f.courses.len() == 0 { none } else { "Courses: " + f.courses.join(", ") },)
  } else if type == "project" {
    entry.title = f.name
    entry.dates = span(f.startDate, f.endDate)
    entry.url = f.url
    entry.meta = (label-of(statuses, f.status), f.category)
    entry.summary = f.description
    entry.lines = (joined(f.keywords, ", "),)
  } else if type == "certificate" {
    entry.title = f.name
    entry.subtitle = f.issuer
    entry.dates = date(f.date)
    entry.url = f.url
  } else if type == "award" {
    entry.title = f.title
    entry.subtitle = f.awarder
    entry.dates = date(f.date)
    entry.summary = f.summary
  } else if type == "publication" {
    entry.title = f.name
    entry.subtitle = f.publisher
    entry.dates = date(f.releaseDate)
    entry.url = f.url
    entry.summary = f.summary
  } else if type == "volunteer" {
    entry.title = f.at("position", default: none)
    entry.subtitle = f.organization
    if entry.title == none { (entry.title, entry.subtitle) = (f.organization, none) }
    entry.dates = span(f.startDate, f.endDate, ongoing: true)
    entry.url = f.url
    entry.summary = f.summary
  } else if type == "generic" {
    entry.title = f.title
    entry.subtitle = joined((f.subtitle, f.organization), ", ")
    entry.dates = span(f.startDate, f.endDate)
    entry.url = f.url
    entry.summary = f.summary
  } else {
    // A type added later still prints: its naming field, then the rest.
    for key in ("name", "title", "institution", "organization", "language") {
      if entry.title == none and f.at(key, default: none) != none { entry.title = f.at(key) }
    }
    entry.lines = f.keys().sorted().map(k => f.at(k)).filter(v => type_of(v) == str and v != entry.title)
  }
  entry
}

// The dates keep their own column, so a long title wraps beside them and not under them.
#let title-line(title, subtitle, dates) = {
  let name = {
    title
    if subtitle != none { text(weight: "regular")[, #subtitle] }
  }
  if dates == none { return name }
  grid(
    columns: (1fr, auto),
    column-gutter: 1em,
    align: (left, right),
    name,
    text(weight: "regular", dates),
  )
}

#let entry-block(entry, item, level, subtitle) = {
  let compact = item.display_style == "compact"
  heading(level: level, title-line(linked(entry.url, entry.title), subtitle, entry.dates))
  if compact { return }
  let meta = joined(entry.meta, " · ")
  if meta != none { par(text(size: 0.95em, style: "italic", meta)) }
  paragraphs(entry.summary)
  for line in present(entry.lines) { par(line) }
  if item.highlights.len() > 0 { list(..item.highlights.map(h => [#h])) }
}

// Skill, language and interest groups read as one line each: a name and its values.
#let line-types = ("skill", "language", "interest")

#let line-entry(type, item) = {
  let f = item.fields
  let (name, detail, values) = if type == "skill" {
    (f.name, f.level, f.keywords)
  } else if type == "language" {
    (f.language, f.fluency, ())
  } else {
    (f.name, none, f.keywords)
  }
  block(above: 0.55em, below: 0.55em, breakable: false, grid(
    columns: (auto, 1fr),
    column-gutter: 0.8em,
    heading(level: 2, {
      name
      if detail != none [ #text(weight: "regular")[(#detail)]]
    }),
    values.join(", "),
  ))
}

// ---- Sections ----

#let work-entries(entries) = {
  let groups = ()
  for item in entries {
    let same = theme.layout.company_grouping and groups.len() > 0 and groups.last().first().fields.name == item.fields.name
    if same { groups.last().push(item) } else { groups.push((item,)) }
  }
  for group in groups {
    if group.len() == 1 {
      let entry = describe("work", group.first().fields)
      entry-block(entry, group.first(), 2, entry.subtitle)
    } else {
      text(fill: accent, heading(level: 2, group.first().fields.name))
      for item in group {
        entry-block(describe("work", item.fields), item, 3, none)
      }
    }
  }
}

#let section(s) = {
  heading(level: 1, s.title)
  if s.entry_type == "work" {
    work-entries(s.entries)
  } else if s.entry_type in line-types {
    let entries = s.entries
    if s.entry_type == "skill" {
      entries = entries.filter(e => e.is_featured) + entries.filter(e => not e.is_featured)
    }
    for item in entries { line-entry(s.entry_type, item) }
  } else {
    for item in s.entries {
      let entry = describe(s.entry_type, item.fields)
      entry-block(entry, item, 2, entry.subtitle)
    }
  }
}

// ---- Page ----

#let location = basics.location
#let contact = present((
  basics.email,
  basics.phone,
  joined((location.address, location.city, joined((location.region, location.postalCode), " "), location.countryCode), ", "),
)) + basics.links.map(l => link(l.url, l.label))

#if basics.name != none {
  block(below: 0.7em, text(font: heading-font, size: 2.1em, weight: "bold", fill: accent, hyphenate: false, basics.name))
}
#if basics.headline != none {
  block(above: 0.7em, below: 0.7em, text(size: 1.15em, basics.headline))
}
#if contact.len() > 0 {
  show link: set text(fill: accent)
  block(below: 1em, text(size: 0.95em, contact.join([ #h(0.35em)·#h(0.35em) ])))
}
#paragraphs(basics.summary)

#for s in data.sections { section(s) }
