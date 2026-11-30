import { afterEach, describe, expect, it, vi } from "vitest"
import { vouchersEnabled } from "./features"

/*
 * A flag dos vouchers. No desenvolvimento e nos testes ela fica ligada; no
 * build de produção só liga com VITE_ENABLE_VOUCHERS=true, exatamente.
 */

afterEach(() => {
  vi.unstubAllEnvs()
})

describe("vouchersEnabled", () => {
  it("fica ligada no desenvolvimento e nos testes, sem nenhuma variável", () => {
    expect(vouchersEnabled()).toBe(true)
  })

  it("no build de produção fica desligada sem a variável", () => {
    vi.stubEnv("DEV", false)
    vi.stubEnv("VITE_ENABLE_VOUCHERS", "")

    expect(vouchersEnabled()).toBe(false)
  })

  it("no build de produção liga com VITE_ENABLE_VOUCHERS=true", () => {
    vi.stubEnv("DEV", false)
    vi.stubEnv("VITE_ENABLE_VOUCHERS", "true")

    expect(vouchersEnabled()).toBe(true)
  })

  it.each(["1", "TRUE", "True", "yes", "false", " true"])(
    "no build de produção, o valor %j não liga (só o texto exato 'true')",
    (valor) => {
      vi.stubEnv("DEV", false)
      vi.stubEnv("VITE_ENABLE_VOUCHERS", valor)

      expect(vouchersEnabled()).toBe(false)
    },
  )
})
