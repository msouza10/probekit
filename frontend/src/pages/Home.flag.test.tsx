import { render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"
import { afterEach, describe, expect, it, vi } from "vitest"
import Home from "./Home"

/* Com os vouchers desligados, a Home nem consulta /api/vouchers. */

afterEach(() => {
  vi.unstubAllEnvs()
  vi.restoreAllMocks()
})

describe("Home e a flag dos vouchers", () => {
  it("desligada, não chama /api/vouchers", async () => {
    vi.stubEnv("DEV", false)
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation(async () => new Response("{}", { status: 500 }))

    render(
      <MemoryRouter>
        <Home />
      </MemoryRouter>,
    )
    await screen.findByRole("heading", { level: 1 })

    expect(
      fetchMock.mock.calls.some((c) => String(c[0]).includes("/api/vouchers")),
    ).toBe(false)
  })
})
