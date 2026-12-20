/**
 * Nome do arquivo sugerido pelo servidor no Content-Disposition (SEG-15). Lê o `filename*` (RFC 6266/5987, UTF-8, é o nome real)
 * e cai para o `filename="..."` (ASCII). Sem nenhum dos dois, ou com escape inválido, devolve `padrao`.
 */
export function nomeDoCabecalho(headers: Pick<Headers, "get">, padrao: string): string {
  const cd = headers.get("Content-Disposition") ?? "";
  const estendido = /filename\*\s*=\s*UTF-8''([^;]+)/i.exec(cd);
  if (estendido) {
    try {
      return decodeURIComponent(estendido[1].trim());
    } catch {
      /* cai para o filename simples */
    }
  }
  const simples = /filename\s*=\s*"([^"]+)"/i.exec(cd) ?? /filename\s*=\s*([^;\s]+)/i.exec(cd);
  return simples ? simples[1] : padrao;
}
