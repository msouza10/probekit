export interface PingResult {
  target: string
  ip_addr: string
  packets_sent: number
  packets_recv: number
  packet_loss: number
  min_rtt: string
  avg_rtt: string
  max_rtt: string
  origin_region?: string
}

export interface MXRecord {
  host: string
  priority: number
}

export interface SRVRecord {
  name: string
  port: number
  priority: number
  weight: number
}

export interface DnsLookupResult {
  domain: string
  addrs: string[]
  cname: string
  mx: MXRecord[]
  txt: string[]
  ns: string[]
  srv: SRVRecord[]
  ip: string[]
  origin_region?: string
}

export interface VoucherItem {
  id: string
  url: string
  title: string
  vendor: string | null
  promotion_name: string | null
  promotion_type: string
  discount_text: string | null
  discount_percent: number | null
  certifications: string[]
  voucher_code: string | null
  start_date: string | null
  end_date: string | null
  regions: string[]
  published_at: string | null
  source_name: string
}

export interface VouchersResponse {
  last_collected_at: string
  generated_at: string
  items: VoucherItem[]
  next_cursor: string | null
}

export interface ApiError {
  error: string
  code: string
}

// Quem hospeda a sonda e onde fica. `PROBE_LOCATION` é o texto de reserva
// quando a resposta não traz `origin_region`.
export const PROBE_PROVIDER = "Oracle Cloud"
export const PROBE_PROVIDER_SHORT = "OCI"
export const PROBE_LOCATION = "São Paulo"

// Nome amigável das regiões da OCI. Aceita a sigla (gru) e o identificador
// (sa-saopaulo-1), porque o metadata pode devolver qualquer uma das formas.
const REGION_LABELS: Record<string, string> = {
  gru: "São Paulo",
  "sa-saopaulo-1": "São Paulo",
  "sa-vinhedo-1": "Vinhedo",
}

/**
 * Texto do selo de origem. Região conhecida vira o nome amigável; desconhecida
 * aparece como veio (sem espaços nas pontas); ausente ou vazia cai no local
 * fixo da sonda.
 */
export function regionLabel(region?: string): string {
  const raw = region?.trim()
  if (!raw) return PROBE_LOCATION
  return REGION_LABELS[raw.toLowerCase()] ?? raw
}

// Em produção VITE_API_BASE_URL aponta para a API (https://api.probekit.cc).
// Vazio, o caminho fica relativo e o proxy do Vite (dev) encaminha para o Go.
function apiUrl(path: string): string {
  const base = String(import.meta.env.VITE_API_BASE_URL ?? "").replace(
    /\/+$/,
    "",
  )
  return `${base}${path}`
}

const BACKEND_UNREACHABLE: ApiError = {
  error: "Não foi possível conectar à API. Tente novamente em instantes.",
  code: "backend_unreachable",
}

export async function runPing(
  target: string,
  count = 5,
  timeout = 2,
): Promise<PingResult> {
  const params = new URLSearchParams({
    target: target.trim(),
    count: String(count),
    timeout: String(timeout),
  })

  try {
    const res = await fetch(apiUrl(`/api/ping?${params.toString()}`))
    const data = await res.json()

    if (!res.ok) {
      throw {
        error: data.error || "Falha ao executar ping",
        code: data.code || "unknown_error",
      } as ApiError
    }

    return data as PingResult
  } catch (err: unknown) {
    if (typeof err === "object" && err !== null && "code" in err) {
      throw err as ApiError
    }
    // Network or server unreachable fallback
    throw { ...BACKEND_UNREACHABLE }
  }
}

export async function runDnsLookup(
  domain: string,
  service?: string,
  proto?: string,
): Promise<DnsLookupResult> {
  const params = new URLSearchParams({ domain: domain.trim() })
  if (service && proto) {
    params.set("service", service.trim())
    params.set("proto", proto.trim())
  }

  try {
    const res = await fetch(apiUrl(`/api/dns-lookup?${params.toString()}`))
    const data = await res.json()

    if (!res.ok) {
      throw {
        error: data.error || "Falha na consulta DNS",
        code: data.code || "unknown_error",
      } as ApiError
    }

    return data as DnsLookupResult
  } catch (err: unknown) {
    if (typeof err === "object" && err !== null && "code" in err) {
      throw err as ApiError
    }
    throw { ...BACKEND_UNREACHABLE }
  }
}

export async function getVouchers(
  opts: { limit?: number; cursor?: string } = {},
): Promise<VouchersResponse> {
  const params = new URLSearchParams()
  if (opts.limit !== undefined) params.set("limit", String(opts.limit))
  if (opts.cursor) params.set("cursor", opts.cursor)
  const query = params.toString()

  try {
    const res = await fetch(apiUrl(`/api/vouchers${query ? `?${query}` : ""}`))
    const data = await res.json()

    if (!res.ok) {
      throw {
        error: data.error || "Falha ao buscar os vouchers",
        code: data.code || "unknown_error",
      } as ApiError
    }

    // Um `200` que não é a lista (uma rota que ainda não existe, um proxy, uma
    // resposta de outra coisa) é erro, e não uma lista vazia.
    if (
      typeof data !== "object" ||
      data === null ||
      !Array.isArray((data as { items?: unknown }).items)
    ) {
      throw {
        error: "A API respondeu em um formato inesperado",
        code: "invalid_response",
      } as ApiError
    }

    return data as VouchersResponse
  } catch (err: unknown) {
    if (typeof err === "object" && err !== null && "code" in err) {
      throw err as ApiError
    }
    throw { ...BACKEND_UNREACHABLE }
  }
}
