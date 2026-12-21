// ROB-89: o corpo do 2xx de qualquer chamada (envios de arquivo do ERP, `call` e o `chamar` do console). Sem dependências (não puxa openapi-fetch):
// o console do dono importa pelo caminho do arquivo e o teste de unidade carrega sozinho. Mesma ideia do `lerTokenRenovado` (ROB-88), para o corpo inteiro.
import { esperaDe, ServidorIndisponivel } from "./renovar-sessao.ts";

/** O 2xx que não é a resposta da API (HTML de portal ou proxy, JSON cortado): «servidor indisponível», com o `Retry-After` da resposta quando se tem uma. */
export const respostaSemJson = (res?: Pick<Response, "headers">): ServidorIndisponivel => new ServidorIndisponivel(esperaDe(res?.headers.get("Retry-After")), false);

/**
 * ROB-91: o openapi-fetch lê o corpo do 2xx como JSON e lança `SyntaxError` quando é HTML (portal de rede, proxy) ou veio cortado; aqui isso vira
 * `ServidorIndisponivel`, como nos envios de arquivo. Serve ao `api.call*` e ao `chamarPublico` (cliente público, sem login).
 */
export const semSyntaxError = <R,>(p: Promise<R>): Promise<R> =>
  p.catch((e: unknown) => {
    throw e instanceof SyntaxError ? respostaSemJson() : e;
  });

/**
 * Lê o JSON de uma resposta que deu certo (2xx). Um proxy, um portal de rede (hotel, aeroporto) ou um balanceador pode responder `200 text/html`, ou
 * cortar o corpo no meio: isso NÃO é a resposta da API. Devolve o JSON válido (inclusive `null`, `0` ou `"texto"`); com `vazioOk`, o corpo vazio ou o `204`
 * devolvem `{}`; qualquer outra coisa lança `ServidorIndisponivel`, que as telas já sabem mostrar. Sem `vazioOk`, o corpo vazio também lança.
 */
export async function lerCorpoJson<T>(res: Pick<Response, "status" | "text" | "headers">, { vazioOk = false }: { vazioOk?: boolean } = {}): Promise<T> {
  try {
    const texto = await res.text();
    if (vazioOk && (res.status === 204 || texto.trim() === "")) return {} as T;
    return JSON.parse(texto) as T;
  } catch {
    throw respostaSemJson(res); // não é JSON, ou o corpo foi interrompido na leitura
  }
}

/** ROB-92: o que o `download` e o `callBlob` aceitam. `html: true` é para quem ESPERA uma página (o DANFSe da NFS-e, `text/html`). */
export type OpcoesArquivo = { html?: boolean; /** Cabeçalhos a mais no pedido (o motivo de uma exportação: `X-Motivo-Exportacao`). */ cabecalhos?: Record<string, string> };

/**
 * ROB-92: o arquivo baixado de um 2xx. Um portal de rede (hotel, aeroporto) ou proxy responde `200 text/html` com a página dele, e um corpo vazio não é
 * arquivo nenhum: nos dois casos a tela salvaria o lixo como `nota.pdf` ou `retorno.xml`. Lança `ServidorIndisponivel` (com o `Retry-After`, como no ROB-89);
 * `{ html: true }` deixa passar o `text/html` de quem o espera, mas o corpo vazio continua recusado.
 */
export function conferirArquivo(res: Pick<Response, "headers">, blob: Blob, { html = false }: OpcoesArquivo = {}): void {
  if (blob.size === 0) throw respostaSemJson(res);
  if (!html && /^\s*text\/html/i.test(res.headers.get("Content-Type") ?? "")) throw respostaSemJson(res);
}
