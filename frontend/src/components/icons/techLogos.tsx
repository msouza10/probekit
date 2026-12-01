import type { ReactNode } from "react"
import {
  siCloudflare,
  siDocker,
  siGithub,
  siGo,
  siGooglegemini,
  siPython,
  siReact,
  siTailwindcss,
  siTerraform,
  siTypescript,
  siVite,
  type SimpleIcon,
} from "simple-icons"

export interface Logo {
  name: string
  viewBox: string
  // Altura do logo; a largura segue a proporção do desenho.
  className: string
  shapes: ReactNode
}

// Só logos reais, todos em cor única (currentColor): ficam opacos e seguem o
// tema, claro ou escuro. Os da simple-icons cabem num quadrado de 24 unidades.
const fromSimpleIcons = (name: string, icon: SimpleIcon): Logo => ({
  name,
  viewBox: "0 0 24 24",
  className: "h-6",
  shapes: <path d={icon.path} />,
})

// Símbolo do Infisical (as duas voltas): são contornos, não áreas, por isso
// ficam com traço em vez de preenchimento.
const infisicalLoops = [
  "M553.632 381.22C533.755 410.306 501.28 450.058 462.327 485.3C411.038 531.702 357.602 562.005 313.064 562.005C214.431 562.005 134 481.453 134 381.502C134 281.552 214.431 201 313.064 201C358.2 201 409.518 229.12 459.031 273.365C497.879 308.079 531.147 348.732 553.632 381.22Z",
  "M599.187 381.097C637.731 435.284 672.832 479.658 709.665 511.711C750.413 547.171 791.204 565.731 839.441 565.731C937.703 565.731 1018 485.272 1018 385.229C1018 285.185 937.703 204.727 839.441 204.727C792.303 204.727 743.893 227.795 697.924 266.716C659.633 299.136 625.717 340.364 599.187 381.097Z",
]

// Logo do Azure em cor única, do catálogo LobeHub (MIT). As divisões do desenho
// original vêm de três tons da mesma cor (opacidade), não de degradês.
const azureShapes = [
  {
    d: "M18.397 15.296H7.4a.51.51 0 00-.347.882l7.066 6.595c.206.192.477.298.758.298h6.226l-2.706-7.775z",
    opacity: 0.75,
  },
  {
    d: "M8.295.857c-.477 0-.9.304-1.053.756L.495 21.605a1.11 1.11 0 001.052 1.466h5.43c.477 0 .9-.304 1.053-.755l1.341-3.975-2.318-2.163a.51.51 0 01.347-.882h3L15.271.857H8.295z",
    opacity: 0.5,
  },
  {
    d: "M17.193 1.613a1.11 1.11 0 00-1.052-.756h-7.81.035c.477 0 .9.304 1.052.756l6.748 19.992a1.11 1.11 0 01-1.052 1.466h-.12 7.895a1.11 1.11 0 001.052-1.466L17.193 1.613z",
    opacity: 1,
  },
]

// Logo do Groq, do catálogo LobeHub (MIT).
const groqPath =
  "M12.036 2c-3.853-.035-7 3-7.036 6.781-.035 3.782 3.055 6.872 6.908 6.907h2.42v-2.566h-2.292c-2.407.028-4.38-1.866-4.408-4.23-.029-2.362 1.901-4.298 4.308-4.326h.1c2.407 0 4.358 1.915 4.365 4.278v6.305c0 2.342-1.944 4.25-4.323 4.279a4.375 4.375 0 01-3.033-1.252l-1.851 1.818A7 7 0 0012.029 22h.092c3.803-.056 6.858-3.083 6.879-6.816v-6.5C18.907 4.963 15.817 2 12.036 2z"

export const logos: Logo[] = [
  fromSimpleIcons("Go", siGo),
  fromSimpleIcons("Python", siPython),
  fromSimpleIcons("React", siReact),
  fromSimpleIcons("TypeScript", siTypescript),
  fromSimpleIcons("Vite", siVite),
  fromSimpleIcons("Tailwind CSS", siTailwindcss),
  fromSimpleIcons("Terraform", siTerraform),
  fromSimpleIcons("Docker", siDocker),
  {
    name: "Microsoft Azure",
    viewBox: "0 0 24 24",
    className: "h-6",
    shapes: azureShapes.map(({ d, opacity }) => (
      <path key={d} d={d} fillOpacity={opacity} />
    )),
  },
  fromSimpleIcons("Gemini", siGooglegemini),
  {
    name: "Groq",
    viewBox: "0 0 24 24",
    className: "h-6",
    shapes: <path d={groqPath} />,
  },
  {
    // O "O" da Oracle (anel arredondado), do catálogo Dashboard Icons: também
    // é contorno, então vai com traço.
    name: "Oracle Cloud",
    viewBox: "0 0 32 20",
    className: "h-5",
    shapes: (
      <path
        d="M10 2a8 8 0 1 0 0 16h12a8 8 0 1 0 0-16z"
        fill="none"
        stroke="currentColor"
        strokeWidth={4}
      />
    ),
  },
  fromSimpleIcons("Cloudflare", siCloudflare),
  fromSimpleIcons("GitHub", siGithub),
  {
    name: "Infisical",
    viewBox: "91 158 970 451",
    className: "h-5",
    shapes: infisicalLoops.map((d) => (
      <path key={d} d={d} fill="none" stroke="currentColor" strokeWidth={86} />
    )),
  },
]

export const logoByName = (name: string): Logo => {
  const logo = logos.find((item) => item.name === name)
  if (!logo) throw new Error(`logo desconhecido: ${name}`)
  return logo
}

/** Só o desenho, em cor única (currentColor), decorativo. */
export function LogoMark({
  logo,
  className = "",
}: {
  logo: Logo
  className?: string
}) {
  return (
    <svg
      viewBox={logo.viewBox}
      fill="currentColor"
      className={`${logo.className} w-auto shrink-0 ${className}`}
      aria-hidden="true"
    >
      {logo.shapes}
    </svg>
  )
}
