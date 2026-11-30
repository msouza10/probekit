import { afterEach, describe, expect, it, vi } from "vitest"
import { getVouchers } from "./api"

/*
 * Um `200` que não é a lista é erro. Hoje a API responde `200` com o JSON da
 * versão em qualquer rota que não existe; sem esta validação o site trataria
 * isso como uma lista de vouchers.
 */

afterEach(() => {
  vi.unstubAllGlobals()
})

function responde(corpo: unknown, status = 200) {
  vi.stubGlobal(
    "fetch",
    vi.fn(() => Promise.resolve(Response.json(corpo, { status }))),
  )
}

describe("getVouchers e o formato da resposta", () => {
  it.each([
    ["o JSON da versão da API", { message: "OK", version: "1.4.0" }],
    ["um objeto sem items", {}],
    ["items que não é lista", { items: "nada" }],
    ["items nulo", { items: null }],
    ["null", null],
    ["um número", 7],
    ["uma lista solta", []],
  ])("rejeita um 200 com %s", async (_nome, corpo) => {
    responde(corpo)

    await expect(getVouchers()).rejects.toMatchObject({
      code: "invalid_response",
    })
  })

  it("aceita uma lista vazia como lista vazia, e não como erro", async () => {
    responde({
      last_collected_at: "2026-11-24T14:00:12Z",
      generated_at: "2026-11-24T14:05:00Z",
      items: [],
      next_cursor: null,
    })

    await expect(getVouchers()).resolves.toMatchObject({ items: [] })
  })

  it("um erro HTTP continua com o código que a API mandou", async () => {
    responde({ error: "indisponível", code: "vouchers_unavailable" }, 503)

    await expect(getVouchers()).rejects.toMatchObject({
      code: "vouchers_unavailable",
    })
  })
})
