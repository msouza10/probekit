import { act, render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"
import { afterEach, describe, expect, it, vi } from "vitest"
import { AnimatedRoutes } from "./AnimatedRoutes"

/* Com os vouchers desligados, /voucher não é uma rota: cai na página 404. */

afterEach(() => {
  vi.unstubAllEnvs()
  vi.unstubAllGlobals()
})

async function abrir(caminho: string) {
  await act(async () => {
    render(
      <MemoryRouter initialEntries={[caminho]}>
        <AnimatedRoutes />
      </MemoryRouter>,
    )
  })
}

describe("AnimatedRoutes e a flag dos vouchers", () => {
  it("desligada, /voucher mostra a página não encontrada e não chama a API", async () => {
    vi.stubEnv("DEV", false)
    const fetchMock = vi.fn(
      async (_entrada: unknown) => new Response("{}", { status: 500 }),
    )
    vi.stubGlobal("fetch", fetchMock)

    await abrir("/voucher")

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Página não encontrada",
      }),
    ).toBeInTheDocument()
    expect(
      fetchMock.mock.calls.some((c) => String(c[0]).includes("/api/vouchers")),
    ).toBe(false)
  })
})
