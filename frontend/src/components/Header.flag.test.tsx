import { render, screen, within } from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { Header } from "./Header"

/* O item "Vouchers" do menu some quando a flag está desligada (features.ts). */

const catalog = vi.hoisted(() => ({ list: [] as unknown[] }))
vi.mock("@/lib/articles", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/articles")>()),
  get articles() {
    return catalog.list
  },
}))

beforeEach(() => {
  catalog.list = []
})

afterEach(() => {
  vi.unstubAllEnvs()
})

function rotulosDoMenu() {
  render(
    <MemoryRouter>
      <Header />
    </MemoryRouter>,
  )
  const nav = screen.getByRole("navigation", { name: "Navegação principal" })
  return within(nav)
    .getAllByRole("link")
    .map((link) => link.textContent)
}

describe("Header e a flag dos vouchers", () => {
  it("desligada, o menu não tem Vouchers", () => {
    vi.stubEnv("DEV", false)

    expect(rotulosDoMenu()).toEqual(["Arquitetura", "Sobre"])
  })

  it("ligada, o menu tem Vouchers antes de Sobre", () => {
    vi.stubEnv("DEV", false)
    vi.stubEnv("VITE_ENABLE_VOUCHERS", "true")

    expect(rotulosDoMenu()).toEqual(["Arquitetura", "Vouchers", "Sobre"])
  })
})
