import { render, screen, within } from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"
import { afterEach, describe, expect, it, vi } from "vitest"
import Sobre from "./Sobre"

const repository = "https://github.com/msouza10/probekit"

function renderPage() {
  return render(
    <MemoryRouter>
      <Sobre />
    </MemoryRouter>,
  )
}

describe("Sobre", () => {
  afterEach(() => vi.unstubAllEnvs())

  const abertura = () =>
    screen.getByRole("heading", { level: 1 }).closest("section") as HTMLElement

  it("com os vouchers ligados, a abertura cita a página e o coletor", () => {
    renderPage()
    const text = abertura().textContent ?? ""
    expect(text).toMatch(
      /por trás das ferramentas, em como a infraestrutura é montada, publicada e mantida no ar\./,
    )
    expect(text).not.toMatch(/Azure|Python/)
    expect(text).toMatch(
      /duas ferramentas, Ping e DNS Lookup, e uma página de Vouchers, que reúne descontos em certificações de TI/,
    )
    expect(
      within(abertura()).getByRole("link", { name: "Vouchers" }),
    ).toHaveAttribute("href", "/voucher")
  })

  it("diz que a API pede 5 minutos de cache, sem garantir o prazo da Cloudflare", () => {
    renderPage()
    const text = screen
      .getByRole("heading", { level: 3, name: "Publicação" })
      .closest("li")?.textContent
    expect(text).toMatch(
      /pede à Cloudflare que guarde a resposta por 5 minutos/,
    )
    expect(text).toMatch(/o prazo efetivo ainda não foi confirmado/)
    expect(text).not.toMatch(/a Cloudflare guarda a resposta por 5 minutos/)
  })

  it("com os vouchers desligados, a abertura não promete a página nem o coletor", () => {
    vi.stubEnv("DEV", false)
    renderPage()
    const text = abertura().textContent ?? ""
    expect(text).toMatch(
      /Por enquanto são duas ferramentas, Ping e DNS Lookup\./,
    )
    expect(text).toMatch(/mantida no ar\./)
    expect(text).not.toMatch(/Vouchers|coletor|Python/)
    expect(
      within(abertura()).queryByRole("link", { name: "Vouchers" }),
    ).toBeNull()
    expect(
      screen
        .getAllByRole("heading", { level: 3 })
        .map((heading) => heading.textContent),
    ).toEqual(["Site", "API", "Servidor", "Entrega"])
  })

  it("tem um h1 e um link para o repositório", () => {
    const { container } = renderPage()
    expect(screen.getAllByRole("heading", { level: 1 })).toHaveLength(1)
    expect(container.querySelector(`a[href="${repository}"]`)).not.toBeNull()
  })

  it("todo link externo da seção de decisões aponta para o repositório", () => {
    renderPage()
    const section = screen
      .getByRole("heading", { level: 2, name: /decisões ficam registradas/ })
      .closest("section") as HTMLElement
    const external =
      section.querySelectorAll<HTMLAnchorElement>('a[href^="http"]')
    expect(external.length).toBeGreaterThan(0)
    for (const anchor of external) {
      expect(anchor.getAttribute("href")).toMatch(
        /^https:\/\/github\.com\/msouza10\/probekit/,
      )
    }
  })

  it("avisa que um ping sem resposta não prova que o destino caiu", () => {
    renderPage()
    const section = screen
      .getByRole("heading", { level: 2, name: /o que não diz/ })
      .closest("section") as HTMLElement
    expect(
      within(section).getByText(/única sonda, em São Paulo/),
    ).toBeInTheDocument()
    expect(
      within(section).getByText(/não prova que o destino/),
    ).toBeInTheDocument()
    expect(
      within(section).getByText(/não dos servidores autoritativos/),
    ).toBeInTheDocument()
  })

  it("mantém a ordem: feito, limites, uso, quem faz, decisões, créditos", () => {
    renderPage()
    const titles = screen
      .getAllByRole("heading", { level: 2 })
      .map((h) => h.textContent)
    expect(titles).toEqual([
      "Do que é feito",
      "O que o resultado diz e o que não diz",
      "Como funciona o uso",
      "Quem faz",
      "Como as decisões ficam registradas",
      "Créditos",
    ])
  })

  it("conta o caminho dos vouchers em quatro etapas, na ordem em que o dado anda", () => {
    renderPage()
    const section = screen
      .getByRole("heading", { level: 2, name: "Do que é feito" })
      .closest("section") as HTMLElement
    const layers = within(section)
      .getAllByRole("heading", { level: 3 })
      .map((h) => h.textContent)
    expect(layers).toEqual([
      "Site",
      "API",
      "Servidor",
      "Coletor",
      "Análise",
      "Banco",
      "Publicação",
      "Entrega",
    ])

    const chipsOf = (layer: string) =>
      within(
        within(section).getByRole("list", { name: `Tecnologias: ${layer}` }),
      )
        .getAllByRole("listitem")
        .map((chip) => chip.textContent)
    expect(chipsOf("Coletor")).toEqual([
      "Python",
      "Docker",
      "Azure Container Apps Job",
    ])
    expect(chipsOf("Análise")).toEqual(["Gemini", "Groq"])
    expect(chipsOf("Banco")).toEqual(["Cosmos DB"])
    expect(chipsOf("Publicação")).toEqual(["API em Go", "Cache da Cloudflare"])

    // Cada etapa diz que é dos vouchers, para não parecer parte do caminho de
    // um pedido de ping.
    for (const layer of ["Coletor", "Análise", "Banco", "Publicação"]) {
      const item = within(section)
        .getByRole("heading", { level: 3, name: layer })
        .closest("li") as HTMLElement
      expect(item.textContent).toMatch(/Vouchers:/)
    }
    expect(
      within(section).getByText(/roda de hora em hora/),
    ).toBeInTheDocument()
    expect(within(section).getByText(/A cada 5 minutos/)).toBeInTheDocument()
  })

  it("liga as ferramentas e a Arquitetura por rotas do próprio site", () => {
    renderPage()
    expect(screen.getByRole("link", { name: "Ping" })).toHaveAttribute(
      "href",
      "/ping",
    )
    expect(screen.getByRole("link", { name: "DNS Lookup" })).toHaveAttribute(
      "href",
      "/dns-lookup",
    )
    expect(screen.getByRole("link", { name: "Arquitetura" })).toHaveAttribute(
      "href",
      "/arquitetura",
    )
  })

  it("diz de onde parte o teste e o limite de uso", () => {
    renderPage()
    const section = screen
      .getByRole("heading", { level: 2, name: "Como funciona o uso" })
      .closest("section") as HTMLElement
    expect(
      within(section).getByText(/não do seu navegador/),
    ).toBeInTheDocument()
    expect(
      within(section).getByText(/50 pedidos a cada 5 minutos/),
    ).toBeInTheDocument()
  })

  it("oferece o caminho para enviar sugestão e não promete multicloud", () => {
    const { container } = renderPage()
    expect(
      screen.getByRole("link", { name: /Enviar sugestão/ }),
    ).toHaveAttribute("href", `${repository}/issues`)
    // AWS só aparece na biografia (experiência de quem faz), nunca como parte
    // do projeto, e o site não promete multicloud.
    const outsideAuthor = [...container.querySelectorAll("section")].filter(
      (section) => section.getAttribute("aria-labelledby") !== "quem-title",
    )
    expect(outsideAuthor.map((s) => s.textContent).join(" ")).not.toMatch(
      /multicloud|\bAWS\b/i,
    )
    // O Azure faz parte do projeto só no caminho dos vouchers. Fora da
    // biografia ele aparece nessas etapas e nos créditos, e em mais nenhum lugar.
    let elsewhere = outsideAuthor
      .filter(
        (section) =>
          section.getAttribute("aria-labelledby") !== "creditos-title",
      )
      .map((section) => section.textContent)
      .join(" ")
    for (const layer of ["Coletor", "Análise", "Banco", "Publicação"]) {
      const item = screen
        .getByRole("heading", { level: 3, name: layer })
        .closest("li") as HTMLElement
      elsewhere = elsewhere.replace(item.textContent ?? "", "")
    }
    expect(elsewhere).not.toMatch(/\bAzure\b/i)
  })

  it("não repete nenhum id", () => {
    const { container } = renderPage()
    const ids = [...container.querySelectorAll("[id]")].map((e) => e.id)
    expect(new Set(ids).size).toBe(ids.length)
  })

  it("mostra quem faz, com a foto e os links", () => {
    renderPage()
    const section = screen
      .getByRole("heading", { level: 2, name: "Quem faz" })
      .closest("section") as HTMLElement
    expect(
      within(section).getByRole("img", { name: "Foto de Marcos Souza" }),
    ).toHaveAttribute("src", "/brand/marcos.webp")
    expect(
      within(section).getByRole("link", { name: "GitHub" }),
    ).toHaveAttribute("href", "https://github.com/msouza10")
    expect(
      within(section).getByRole("link", { name: "LinkedIn" }),
    ).toBeInTheDocument()
  })

  it("mantém o papel de cada camada e a apresentação de quem faz", () => {
    renderPage()
    expect(screen.getByText("O que você abre no navegador")).toBeInTheDocument()
    expect(
      screen.getByText("Infraestrutura · Cloud · DevOps"),
    ).toBeInTheDocument()
    expect(screen.getByText(/Linux Essentials/)).toBeInTheDocument()
  })
})
