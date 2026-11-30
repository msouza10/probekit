import { describe, expect, it } from "vitest"
import { mockVouchersDocument } from "./mockVouchers.ts"

const now = new Date("2026-11-26T12:00:00Z")

describe("mockVouchersDocument", () => {
  it("é o documento único da API: as chaves do contrato e nenhuma de paginação", () => {
    const doc = mockVouchersDocument(now)

    expect(Object.keys(doc).sort()).toEqual([
      "generated_at",
      "items",
      "last_collected_at",
    ])
  })

  it("traz a lista inteira, sem repetir ids, o bastante para várias páginas", () => {
    const { items } = mockVouchersDocument(now)

    const ids = items.map((i) => i.id)
    expect(new Set(ids).size).toBe(ids.length)
    expect(items.length).toBeGreaterThan(50)
  })

  it("last_collected_at é anterior a generated_at, que é a hora pedida", () => {
    const doc = mockVouchersDocument(now)

    expect(doc.generated_at).toBe(now.toISOString())
    expect(new Date(doc.last_collected_at).getTime()).toBeLessThan(
      now.getTime(),
    )
  })

  it("tem vigentes e encerrados, e o tipo de dado do contrato", () => {
    const { items } = mockVouchersDocument(now)
    const hoje = "2026-11-26"

    expect(items.some((i) => i.end_date && i.end_date >= hoje)).toBe(true)
    expect(items.some((i) => i.end_date && i.end_date < hoje)).toBe(true)
    expect(items.some((i) => i.end_date === null)).toBe(true)
  })
})
