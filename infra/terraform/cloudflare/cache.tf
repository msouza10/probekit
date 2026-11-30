# Cache de borda da resposta de /api/vouchers (ADR-0017, decisão f).
#
# A API responde com `Cache-Control: public, max-age=60, s-maxage=<N>, stale-if-error=86400`
# e com `Access-Control-Allow-Origin: *` (um dado público, então a mesma cópia vale para
# qualquer origem). A Cloudflare não guarda JSON por padrão, então esta regra:
#   - marca a resposta como elegível para cache;
#   - usa o TTL do Cache-Control da origem (`respect_origin`);
#   - ignora a query string na chave, para ninguém esvaziar o cache com `?x=1`.
#
# Só vale para este caminho deste host. Respostas sem Cache-Control (os erros saem com
# `no-store`) não são guardadas.
#
# ATENÇÃO: uma zona só tem UM ruleset por fase. Se já existirem regras de cache criadas
# à mão no painel (por exemplo as do experimento do `s-maxage`), apague-as antes do
# `apply`, ou importe o ruleset existente, senão o `apply` falha com "ruleset already
# exists". O plano grátis pode impor um TTL mínimo de borda de 2 horas (cenário B da
# ADR-0017); só o experimento diz.
resource "cloudflare_ruleset" "vouchers_cache" {
  zone_id     = var.zone_id
  name        = "cache-vouchers"
  description = "Cache de borda de /api/vouchers (ADR-0017)"
  kind        = "zone"
  phase       = "http_request_cache_settings"

  rules = [
    {
      ref         = "cache_vouchers"
      description = "Guarda a resposta de /api/vouchers pelo Cache-Control da origem, sem a query string na chave"
      expression  = "(http.host eq \"api.${var.fqdn_name}\" and http.request.uri.path eq \"/api/vouchers\")"
      action      = "set_cache_settings"
      enabled     = true
      action_parameters = {
        cache = true
        edge_ttl = {
          mode = "respect_origin"
        }
        cache_key = {
          custom_key = {
            query_string = {
              exclude = {
                all = true
              }
            }
          }
        }
      }
    }
  ]
}
