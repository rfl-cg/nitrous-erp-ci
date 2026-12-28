// CRM-G07: o envio de um arquivo para o «Ler pedido», usado pelo Assistente e pela caixa de conversas.
import type { Schemas } from "@nitrous/api-client";
import type { QueryClient } from "@tanstack/react-query";
import { api } from "../../lib/session";

/** Duração do áudio em ms (o servidor confere o tamanho contra ela). Sem metadados, estima pelo tamanho (≈16 KB/s de voz comprimida). */
function duracaoDoAudio(f: Blob): Promise<number> {
  const estimada = Math.min(60_000, Math.max(300, Math.round((f.size / 16_000) * 1000)));
  return new Promise((ok) => {
    const url = URL.createObjectURL(f); // blob-url:ok revogada em fim(), que roda em qualquer desfecho (metadados, erro ou prazo)
    const a = new Audio();
    const fim = (ms: number) => { URL.revokeObjectURL(url); ok(ms); };
    const t = setTimeout(() => fim(estimada), 3000);
    a.preload = "metadata";
    a.onloadedmetadata = () => { clearTimeout(t); fim(Number.isFinite(a.duration) && a.duration > 0 ? Math.min(60_000, Math.max(300, Math.ceil(a.duration * 1000))) : estimada); };
    a.onerror = () => { clearTimeout(t); fim(estimada); };
    a.src = url;
  });
}

/** Lê foto, PDF, planilha ou áudio de um pedido e devolve o rascunho; nada é gravado. O tipo do Blob vai no Content-Type. */
export async function lerArquivoDoPedido(arquivo: Blob): Promise<Schemas["LeituraPedido"]> {
  const duracao = arquivo.type.startsWith("audio/") ? await duracaoDoAudio(arquivo) : 0;
  return (await api.call(api.client.POST("/ia/pedido-vivo/ler-arquivo", { params: { query: { duracao_ms: duracao } }, body: arquivo, bodySerializer: (b: unknown) => b as BodyInit, headers: { "Content-Type": arquivo.type || "application/octet-stream" } } as never))) as Schemas["LeituraPedido"];
}

/** Depois de o pedido mudar pela conversa ou pela leitura, as telas de pedidos, orçamentos e vendas buscam de novo. */
export const refrescaTelasDoPedido = (qc: QueryClient) =>
  void qc.invalidateQueries({ predicate: (q) => /pedido|orcament|venda/i.test(JSON.stringify(q.queryKey)) });
