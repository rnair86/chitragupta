// cover-letter-classic: a single-column business cover letter (template-data.v1 section 2.3-2.4).
// Every value from data.json is printed as text. Nothing here turns it into markup or code.

#let data = json("data.json")
#let theme = json("theme.json")
#let sender = data.sender
#let letter = data.letter

#let accent = rgb(theme.colors.accent)
#let heading-font = theme.fonts.heading
#let margins = theme.page.margins_mm
#let body-size = theme.fonts.size_pt * 1pt

#set document(
  title: data.document.title,
  author: if sender.name == none { () } else { sender.name },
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
#set text(font: theme.fonts.body, size: body-size, fill: rgb(theme.colors.text), lang: "en")
#set par(leading: 0.65em, spacing: 0.9em, justify: false)
#set list(indent: 0.5em, body-indent: 0.6em, spacing: 0.5em, marker: text(fill: accent)[•])
#set enum(indent: 0.5em, body-indent: 0.6em, spacing: 0.5em)
#show link: set text(fill: accent)

// Wrap unbroken tokens that exceed the text width so long URLs or words never overflow the margin.
#let paper-width = if theme.page.paper == "a4" { 210mm } else { 215.9mm }
#let text-width = paper-width - (margins.left + margins.right) * 1mm
#let unbreakable = regex("[\S\u{a0}\u{2007}\u{202f}]{8,}")
#let glued-words = regex("[^\u{a0}\u{2007}\u{202f}]*[\u{a0}\u{2007}\u{202f}]|[^\u{a0}\u{2007}\u{202f}]+")
#let fit(token, room) = {
  if measure(token).width <= room { return token }
  token.text.matches(glued-words)
    .map(m => if measure(m.text).width <= room { m.text } else { m.text.clusters().join("\u{200B}") })
    .join("\u{200B}")
}
#show unbreakable: it => context fit(it, text-width)

// ---- Helpers ----

#let present(values) = values.filter(v => v != none)

#let multiline-text(value) = value.split("\n").map(line => text(line)).join(linebreak())

#let render-inline(node) = {
  let kind = node.type
  if kind == "text" {
    text(node.text)
  } else if kind == "bold" {
    strong(node.children.map(render-inline).join())
  } else if kind == "italic" {
    emph(node.children.map(render-inline).join())
  } else if kind == "link" {
    link(node.url, node.label.map(render-inline).join())
  }
}

#let render-inlines(nodes) = nodes.map(render-inline).join()

// Inside list/enum items, subtract indent, body-indent, and widest marker width from text-width.
#let render-block(b) = {
  let kind = b.type
  if kind == "paragraph" {
    par(render-inlines(b.inlines))
  } else if kind == "bullet_list" {
    show unbreakable: it => context fit(it, text-width - 1.1 * body-size - measure([•]).width)
    list(..b.items.map(item => render-inlines(item.inlines)))
  } else if kind == "numbered_list" {
    let last = str(b.start + b.items.len() - 1) + "."
    show unbreakable: it => context fit(it, text-width - 1.1 * body-size - measure(last).width)
    enum(start: b.start, ..b.items.map(item => render-inlines(item.inlines)))
  }
}

// ---- Sender Header ----

#let has-sender = present((sender.name, sender.email, sender.phone, sender.address, sender.monogram)).len() > 0
#let contact-parts = present((sender.email, sender.phone)).map(v => text(v))

#if has-sender {
  block(
    below: 1.4em,
    width: 100%,
    inset: (bottom: 0.7em),
    stroke: (bottom: 0.75pt + accent),
    {
      if sender.name != none or sender.monogram != none {
        block(below: 0.4em, {
          if sender.monogram != none {
            box(
              baseline: 15%,
              inset: (x: 0.45em, y: 0.2em),
              radius: 2pt,
              stroke: 0.75pt + accent,
              text(font: heading-font, size: body-size * 0.9, weight: "bold", fill: accent, sender.monogram),
            )
            if sender.name != none { h(0.6em) }
          }
          if sender.name != none {
            text(font: heading-font, size: body-size * 1.65, weight: "bold", fill: accent, hyphenate: false, sender.name)
          }
        })
      }
      if contact-parts.len() > 0 {
        block(above: 0.2em, below: 0.25em, par(text(size: 0.92em, contact-parts.join([ #h(0.35em)·#h(0.35em) ]))))
      }
      if sender.address != none {
        block(above: 0.2em, below: 0em, par(text(size: 0.92em, multiline-text(sender.address))))
      }
    },
  )
}

// ---- Date & Recipient ----

#if letter.date != none {
  block(below: 1em, par(text(letter.date)))
}

#let recipient-lines = ()
#if letter.recipient_name != none {
  recipient-lines.push(text(font: heading-font, weight: "bold", letter.recipient_name))
}
#if letter.recipient_title != none {
  recipient-lines.push(text(letter.recipient_title))
}
#if letter.recipient_org != none {
  recipient-lines.push(text(letter.recipient_org))
}
#if letter.recipient_address != none {
  recipient-lines.push(multiline-text(letter.recipient_address))
}
#if recipient-lines.len() > 0 {
  block(below: 1.1em, par(recipient-lines.join(linebreak())))
}

// ---- Subject & Salutation ----

#if letter.subject != none {
  block(below: 1em, par(text(font: heading-font, weight: "bold", fill: accent, letter.subject)))
}

#if letter.salutation != none {
  block(below: 0.9em, par(text(letter.salutation)))
}

// ---- Body ----

#for b in data.blocks {
  render-block(b)
}

// ---- Closing & Signature ----

#if letter.closing != none or letter.signature != none {
  block(above: 1.2em, breakable: false, {
    if letter.closing != none {
      text(letter.closing)
    }
    if letter.closing != none and letter.signature != none {
      v(1.1em)
    }
    if letter.signature != none {
      text(font: heading-font, weight: "bold", letter.signature)
    }
  })
}
