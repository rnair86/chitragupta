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

// A token with no break opportunity would overflow its space. Only one wider than that space gets
// break points, so ordinary words, emails and URLs stay whole for text extraction.
#let paper-width = if theme.page.paper == "a4" { 210mm } else { 215.9mm }
#let text-width = paper-width - (margins.left + margins.right) * 1mm
// Non-breaking spaces glue words into one token, so it breaks after them before inside a word.
#let unbreakable = regex("[\S\u{a0}\u{2007}\u{202f}]{8,}")
#let glued-words = regex("[^\u{a0}\u{2007}\u{202f}]*[\u{a0}\u{2007}\u{202f}]|[^\u{a0}\u{2007}\u{202f}]+")
#let fit(token, room) = {
  if measure(token).width <= room { return token }
  token.text.matches(glued-words)
    .map(m => if measure(m.text).width <= room { m.text } else { m.text.clusters().join("\u{200B}") })
    .join("\u{200B}")
}
// Half a skill row, less its gutter, is the narrowest column outside the title row.
#let longest-token = (text-width - 0.8 * body-size) / 2
#show unbreakable: it => context fit(it, longest-token)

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

#let count(n, unit) = if n > 0 { str(n) + " " + unit + if n > 1 { "s" } }

#let month-index(value) = {
  let m = if value != none { value.match(regex("^(\d{4})-(\d{2})")) }
  if m != none { int(m.captures.at(0)) * 12 + int(m.captures.at(1)) - 1 }
}

// How long a role lasted, counting both end months; year-only dates are too coarse. An ongoing
// role runs to the revision date, which datetime.today() reads from the creation timestamp.
#let duration(start, end) = {
  let until = if end == none { datetime.today().display("[year]-[month]-[day]") } else { end }
  let from = month-index(start)
  let to = month-index(until)
  if from == none or to == none { return none }
  // ISO dates sort as text. An end before the start, at the precision both have, is no tenure.
  let shared = calc.min(start.len(), until.len())
  if until.slice(0, shared) < start.slice(0, shared) { return none }
  let total = to - from + 1
  joined((count(calc.quo(total, 12), "yr"), count(calc.rem(total, 12), "mo")), " ")
}

#let tenure(f) = joined((span(f.startDate, f.endDate, ongoing: true), duration(f.startDate, f.endDate)), " · ")

#let employment = (
  full_time: "Full-time",
  part_time: "Part-time",
  contract: "Contract",
  internship: "Internship",
  freelance: "Freelance",
  career_break: "Career break",
)
#let statuses = (active: "Active", coming_soon: "Coming soon", archived: "Archived")
#let label-of(labels, value) = if value == none { none } else { labels.at(value, default: value) }

// "other" says nothing on a resume line.
#let employment-label(value) = if value == "other" { none } else { label-of(employment, value) }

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
#let describe(kind, f) = {
  let entry = (title: none, subtitle: none, dates: none, url: none, meta: (), summary: none, lines: ())
  if kind == "work" {
    entry.title = f.position
    entry.subtitle = f.name
    entry.dates = tenure(f)
    entry.url = f.url
    entry.meta = (f.location, employment-label(f.employment_type))
    entry.summary = f.summary
  } else if kind == "education" {
    let degree = joined((f.studyType, f.area), ", ")
    entry.title = if degree == none { f.institution } else { degree }
    entry.subtitle = if degree == none { none } else { f.institution }
    entry.dates = span(f.startDate, f.endDate)
    entry.meta = (if f.score == none { none } else { "Score: " + f.score },)
    entry.lines = (if f.courses.len() == 0 { none } else { "Courses: " + f.courses.join(", ") },)
  } else if kind == "project" {
    entry.title = f.name
    entry.dates = span(f.startDate, f.endDate)
    entry.url = f.url
    entry.meta = (label-of(statuses, f.status), f.category)
    entry.summary = f.description
    entry.lines = (joined(f.keywords, ", "),)
  } else if kind == "certificate" {
    entry.title = f.name
    entry.subtitle = f.issuer
    entry.dates = date(f.date)
    entry.url = f.url
  } else if kind == "award" {
    entry.title = f.title
    entry.subtitle = f.awarder
    entry.dates = date(f.date)
    entry.summary = f.summary
  } else if kind == "publication" {
    entry.title = f.name
    entry.subtitle = f.publisher
    entry.dates = date(f.releaseDate)
    entry.url = f.url
    entry.summary = f.summary
  } else if kind == "volunteer" {
    entry.title = f.at("position", default: none)
    entry.subtitle = f.organization
    if entry.title == none { (entry.title, entry.subtitle) = (f.organization, none) }
    entry.dates = tenure(f)
    entry.url = f.url
    entry.summary = f.summary
  } else if kind == "generic" {
    entry.title = f.title
    entry.subtitle = joined((f.subtitle, f.organization), ", ")
    entry.dates = span(f.startDate, f.endDate)
    entry.url = f.url
    entry.summary = f.summary
  } else {
    // A type added later still prints: its naming field, then the rest.
    let naming = ("name", "title", "institution", "organization", "language").find(k => f.at(k, default: none) != none)
    if naming != none { entry.title = f.at(naming) }
    entry.lines = f.keys().sorted().filter(k => k != naming).map(k => {
      let value = f.at(k)
      if type(value) == array { joined(value, ", ") } else { value }
    })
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
  // The dates can leave the title less room than other text has.
  let titled = {
    show unbreakable: it => context fit(it, text-width - measure(text(weight: "regular", dates)).width - body-size)
    name
  }
  grid(
    columns: (1fr, auto),
    column-gutter: 1em,
    align: (left, right),
    titled,
    text(weight: "regular", dates),
  )
}

// A short entry stays on one page. A longer one breaks between highlights, keeping its opening
// lines with the first of them.
#let entry-block(entry, item, level, subtitle) = {
  let title = heading(level: level, title-line(linked(entry.url, entry.title), subtitle, entry.dates))
  if item.display_style == "compact" { return title }
  let meta = joined(entry.meta, " · ")
  let opening = {
    title
    if meta != none { par(text(size: 0.95em, style: "italic", meta)) }
    paragraphs(entry.summary)
    for line in present(entry.lines) { par(line) }
  }
  let highlights = if item.highlights.len() > 0 { list(..item.highlights.map(h => [#h])) }
  // A summary this long could fill a page on its own, so it has to be free to break.
  let short = entry.summary == none or entry.summary.len() < 1500
  let whole = short and item.highlights.len() <= 2
  block(
    above: if level == 2 { 1em } else { 0.8em },
    below: 0.7em,
    breakable: not short,
    sticky: not whole and highlights != none,
    if whole { opening + highlights } else { opening },
  )
  if not whole { highlights }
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
  let label = {
    name
    if detail != none [ #text(weight: "regular")[(#detail)]]
  }
  // A wide name takes half the row, so it wraps and leaves room for its values.
  block(above: 0.55em, below: 0.55em, breakable: false, context {
    let wide = measure(text(font: heading-font, weight: "bold", label)).width > longest-token
    grid(
      columns: (if wide { 1fr } else { auto }, 1fr),
      column-gutter: 0.8em,
      heading(level: 2, label),
      if values.len() > 0 { par(values.join(", ")) },
    )
  })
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
