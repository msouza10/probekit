import { Diagram, type DiagramStep } from "./Diagram"
import { Node, Zone, arrow, delay } from "./svgParts"

const steps: DiagramStep[] = [
  {
    title: "GitHub Actions inicia o planejamento",
    tag: "plan",
    detail:
      "O job usa OIDC para buscar variáveis e a senha no Infisical. A chave da OCI vem dos secrets do GitHub. O Terraform consulta a Oracle Cloud e gera o plano.",
  },
  {
    title: "O job cifra e guarda o plano",
    detail: "O artefato cifrado fica disponível por um dia.",
  },
  {
    title: "A aprovação manual libera o deploy",
    tag: "production",
    detail:
      "O job baixa o artefato e usa OIDC para buscar a mesma senha no Infisical e decifrar o plano.",
  },
  {
    title: "O Terraform aplica o plano revisado",
    detail:
      "A chave da OCI vem dos secrets de produção. Na instalação inicial, o job usa a chave SSH e o material TLS desse ambiente para configurar a API nas VMs.",
  },
]

const summary =
  "O GitHub Actions cifra o plano no ambiente de planejamento. Em produção, só depois da aprovação o job baixa o artefato, decifra o plano e aplica as mudanças na Oracle Cloud."
const links = [
  ["M300 68 V120", "down", 300, 120],
  ["M196 152 H214", "right", 214, 152],
  ["M404 152 H386", "left", 386, 152],
  ["M300 184 V211", "down", 300, 211],
  ["M300 275 V302 H153 V318", "down", 153, 318],
  ["M300 275 V302 H447 V318", "down", 447, 318],
  ["M153 382 V467 H214", "right", 214, 467],
  ["M447 382 V427 H300 V435", "down", 300, 435],
  ["M404 467 H386", "left", 386, 467],
  ["M300 499 V526", "down", 300, 526],
  ["M196 558 H214", "right", 214, 558],
  ["M386 558 H404", "right", 404, 558],
  ["M300 590 V617", "down", 300, 617],
  ["M196 649 H214", "right", 214, 649],
  ["M300 681 V705", "down", 300, 705],
] as const

export function DeployAccessDiagram() {
  return (
    <Diagram
      id="acesso-deploy"
      title="Do plano cifrado ao deploy da API"
      summary={summary}
      steps={steps}
    >
      {(ids) => (
        <svg
          viewBox="0 0 600 783"
          className="mx-auto w-full max-w-[560px] font-sans"
          role="img"
          aria-labelledby={`${ids.title} ${ids.summary}`}
        >
          <title id={ids.title}>Do plano cifrado ao deploy da API</title>
          <desc id={ids.summary}>
            {summary} {steps.map(({ detail }) => detail).join(" ")}
          </desc>
          <Zone
            x={4}
            y={87}
            width={592}
            height={204}
            label="Ambiente: plan"
            labelY={109}
          />
          <Zone
            x={4}
            y={402}
            width={592}
            height={374}
            label="Ambiente: production"
            labelY={424}
          />
          <g
            fill="none"
            strokeLinecap="round"
            strokeLinejoin="round"
            className="stroke-muted-foreground"
          >
            {links.map(([path, direction, x, y], index) => (
              <g key={path}>
                <path
                  d={path}
                  pathLength="1"
                  className="diagram-draw"
                  style={delay(index * 0.055)}
                />
                <path
                  d={arrow(direction, x, y)}
                  className="diagram-pop"
                  style={delay(index * 0.055 + 0.18)}
                />
              </g>
            ))}
          </g>
          <Node
            box={{ x: 214, y: 4, w: 172 }}
            name="GitHub Actions"
            enter={0}
          />
          <Node
            box={{ x: 12, y: 120, w: 184 }}
            name="Secrets do GitHub"
            lines={[{ text: "Chave da OCI" }]}
            enter={0.1}
          />
          <Node
            box={{ x: 214, y: 120, w: 172 }}
            name="Terraform Plan"
            lines={[{ text: "Consulta à Oracle Cloud" }]}
            enter={0.15}
          />
          <Node
            box={{ x: 404, y: 120, w: 184 }}
            name="Infisical via OIDC"
            lines={[{ text: "Variáveis e senha" }]}
            enter={0.2}
          />
          <Node
            box={{ x: 214, y: 211, w: 172 }}
            name="Cifrar o plano"
            enter={0.3}
          />
          <Node
            box={{ x: 60, y: 318, w: 186 }}
            name="Artefato cifrado"
            lines={[{ text: "Retenção de 1 dia" }]}
            enter={0.4}
          />
          <Node
            box={{ x: 354, y: 318, w: 186 }}
            name="Aprovação manual"
            gate
            enter={0.45}
          />
          <Node
            box={{ x: 214, y: 435, w: 172 }}
            name="Decifrar o plano"
            lines={[{ text: "Job de deploy" }]}
            enter={0.55}
          />
          <Node
            box={{ x: 404, y: 435, w: 184 }}
            name="Infisical via OIDC"
            lines={[{ text: "Mesma senha" }]}
            enter={0.55}
          />
          <Node
            box={{ x: 12, y: 526, w: 184 }}
            name="Secrets do GitHub"
            lines={[{ text: "Chave da OCI" }]}
            enter={0.6}
          />
          <Node
            box={{ x: 214, y: 526, w: 172 }}
            name="Terraform Apply"
            enter={0.65}
          />
          <Node
            box={{ x: 404, y: 526, w: 184 }}
            name="Oracle Cloud"
            external
            enter={0.7}
          />
          <Node
            box={{ x: 12, y: 617, w: 184 }}
            name="Secrets do GitHub"
            lines={[{ text: "Chave SSH e material TLS" }]}
            enter={0.7}
          />
          <Node
            box={{ x: 214, y: 617, w: 172 }}
            name="Instalação inicial"
            enter={0.75}
          />
          <Node
            box={{ x: 214, y: 705, w: 172 }}
            name="VMs do ProbeKit"
            external
            enter={0.9}
          />
        </svg>
      )}
    </Diagram>
  )
}
