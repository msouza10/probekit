import { describe, expect, it } from "vitest"
import { sitemapEntries } from "./sitemap"
import { buildPages } from "./siteMeta"

/*
 * Com os vouchers desligados no build, a página /voucher não entra nos
 * metadados, e por isso também não entra no sitemap, na pré-renderização nem
 * nas imagens de compartilhamento: tudo isso sai de `pages`.
 */

describe("buildPages e a flag dos vouchers", () => {
  it("com os vouchers desligados, /voucher some e as outras páginas ficam", () => {
    const pages = buildPages([], { vouchers: false })

    expect(pages["/voucher"]).toBeUndefined()
    expect(Object.keys(pages)).toEqual(
      expect.arrayContaining(["/", "/arquitetura", "/sobre"]),
    )
  })

  it("com os vouchers ligados, /voucher existe", () => {
    expect(buildPages([], { vouchers: true })["/voucher"]).toBeDefined()
  })

  it("sem opção, usa a flag do ambiente (nos testes, ligada)", () => {
    expect(buildPages([])["/voucher"]).toBeDefined()
  })

  it("o sitemap não lista /voucher quando está desligado", () => {
    const entradas = sitemapEntries(buildPages([], { vouchers: false }))

    expect(entradas.map((e) => e.path)).not.toContain("/voucher")
  })
})
