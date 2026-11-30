/**
 * Os vouchers (a página `/voucher`, o item do menu e o destaque da Home) só vão
 * ao ar quando a rota `GET /api/vouchers` da API existe. Até lá o build de
 * produção os esconde: `VITE_ENABLE_VOUCHERS=true` os liga.
 *
 * No desenvolvimento (`npm run dev`, com a API falsa) e nos testes eles ficam
 * sempre ligados, para o trabalho do dia a dia não depender da variável.
 *
 * É uma função, e não uma constante, para os testes poderem trocar o ambiente.
 */
export function vouchersEnabled(): boolean {
  return (
    import.meta.env.DEV === true ||
    import.meta.env.VITE_ENABLE_VOUCHERS === "true"
  )
}
