# The Fineprint look

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="logo-dark.svg">
    <img src="logo-light.svg" alt="Fineprint" width="320">
  </picture>
</p>

**The idea.** Fine print that you can read. Thin lines grow bold and end in a check mark, and the name goes from thin "fine" to bold "print".

| File | Use it for |
|---|---|
| `logo-light.svg`, `logo-dark.svg` | The name, on a light or a dark background |
| `logo-animated-light.svg`, `logo-animated-dark.svg` | The top of a page. The logo draws itself once |
| `mark-light.svg`, `mark-dark.svg` | The symbol alone |
| `icon.svg` | A square icon |
| `social-preview.png` | The picture for shared links (1280 by 640) |

## Colors

| | Color | Use |
|---|---|---|
| Blue | `#8db4f0` | The check, buttons and accents. Text on it is always ink |
| Ink | `#14171c` | Text, and the dark background |
| Paper | `#eceef2` | Text on the dark background |
| Red, orange, green | `#c8372d`, `#d9730d`, `#217a45` | Only for risky, needs attention and working |

## Please

- Leave space around the logo, at least the height of the check mark.
- Do not change its colors, stretch it or redraw it.
- In text, write "Fineprint", and `fineprint` for the command.
- You may use the logo to talk about Fineprint or to link to it. The Apache license covers the code, and does not give the right to use the name or the logo for a different product.

## Change it

The shapes are in [`internal/brand`](../../internal/brand/brand.go). `go run ./tools/gendocs` draws every SVG file here and the pictures in `docs/images`. All animations stand still when a person has asked their system for less motion.

`social-preview.png` is a picture of `social-preview.svg`, taken in a browser at 1280 by 640.
