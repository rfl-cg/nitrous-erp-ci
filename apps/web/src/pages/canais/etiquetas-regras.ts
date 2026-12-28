// Regras, consultas e ações compartilhadas de Etiquetas e Separação dos canais (computador, tablet e celular — CEL-08).
import type { Schemas } from "@nitrous/api-client";
import { keepPreviousData, useIsMutating, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { modoToque } from "../../lib/documentos";
import { msgErro } from "../../lib/erro";
import { abrirBlobEmAba, nomeDoCabecalho, salvarArquivo } from "../../lib/format";
import { api } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { POR_PAGINA } from "./comum";

export type PedidoEtiqueta = Schemas["PedidoEtiqueta"];
export type LoteEtiqueta = Schemas["LoteEtiqueta"];
export type FalhaEtiqueta = Schemas["FalhaEtiqueta"];
export type ListaSeparacao = Schemas["ListaSeparacao"];

export const FILTROS_ETIQUETAS = [
  { v: "a_imprimir", t: "A imprimir" },
  { v: "geradas", t: "Geradas" },
  { v: "impressas", t: "Impressas" },
  { v: "com_erro", t: "Com erro" },
  { v: "", t: "Todos" },
] as const;

export type FiltroEtiqueta = (typeof FILTROS_ETIQUETAS)[number]["v"];
export const MAX_LOTE_ETIQUETAS = 200;

export const ESTADO_ETIQUETA: Record<PedidoEtiqueta["etiqueta"], { texto: string; tom: "ok" | "wait" | "cancel" | "draft" | "info" }> = {
  a_imprimir: { texto: "A imprimir", tom: "draft" },
  gerada: { texto: "Gerada, pendente de impressão", tom: "info" },
  impressa: { texto: "Impressa", tom: "ok" },
  erro: { texto: "Com erro", tom: "cancel" },
};

export const ROTULO_FALHA_ETIQUETA: Record<FalhaEtiqueta["codigo"], string> = {
  ja_impressa: "Já impressa",
  sem_envio: "Sem envio",
  cancelado: "Cancelado",
  nao_liberada: "Não liberada",
  canal: "Falha do canal",
  reconectar: "Reconectar a conta",
  sem_suporte: "Sem suporte",
};

/** Abre o PDF numa aba para imprimir (computador); no toque, entrega ao seletor de documentos do aparelho. */
export function abrirParaImprimirEtiqueta(blob: Blob, nome: string) {
  if (modoToque()) return salvarArquivo(blob, nome);
  abrirBlobEmAba(blob, { seBloqueada: () => salvarArquivo(blob, nome) });
}

export function useEtiquetasCanaisQuery(filtro: FiltroEtiqueta, q: string, conta: string, de: string, ate: string, pagina: number, ativo: boolean) {
  return useQuery({
    queryKey: ["canais", "etiquetas", filtro, q, conta, de, ate, pagina],
    enabled: ativo,
    queryFn: () =>
      api.call(
        api.client.GET("/canais/pedidos/etiquetas", {
          params: { query: { situacao: filtro || undefined, busca: q || undefined, conta_id: conta || undefined, de: de || undefined, ate: ate || undefined, page: pagina, per_page: POR_PAGINA } },
        }),
      ),
    placeholderData: keepPreviousData,
    refetchInterval: 30_000,
  });
}

export function useListaSeparacaoQuery(ids: string[] | null) {
  return useQuery({
    queryKey: ["canais", "separacao", ids],
    enabled: Boolean(ids),
    queryFn: () => api.call(api.client.POST("/canais/pedidos/separacao", { body: { pedido_ids: ids! } })),
  });
}

export function useGerarEtiquetas(formato: "pdf" | "zpl", reimprimir: boolean, onGerou: (r: Schemas["GerarEtiquetasOut"]) => void) {
  const toast = useToast();
  const qc = useQueryClient();
  const mutationKey = ["canais", "gerar-etiquetas"];
  const emCurso = useIsMutating({ mutationKey }) > 0;
  const gerar = useMutation({
    mutationKey,
    mutationFn: (ids: string[]) => api.call(api.client.POST("/canais/pedidos/etiquetas", { body: { pedido_ids: ids, formato, reimprimir } })),
    onSuccess: (r) => {
      onGerou(r);
      qc.invalidateQueries({ queryKey: ["canais", "etiquetas"] });
    },
    onError: (e) => toast(msgErro(e)),
  });
  return { ...gerar, isPending: emCurso || gerar.isPending };
}

export function useMarcarEtiquetasImpressas(onMarcou: (loteId: string) => void) {
  const toast = useToast();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (lote: LoteEtiqueta) => api.call(api.client.POST("/canais/pedidos/etiquetas/{id}/impressas", { params: { path: { id: lote.id } } })),
    onSuccess: (_, lote) => {
      onMarcou(lote.id);
      toast("Etiquetas marcadas como impressas.");
      qc.invalidateQueries({ queryKey: ["canais", "etiquetas"] });
    },
    onError: (e) => toast(msgErro(e)),
  });
}

export function useBaixarSeparacaoPdf(ids: string[] | null) {
  const toast = useToast();
  return useMutation({
    mutationFn: async () => {
      const { blob, response } = await api.callBlob(api.client.POST("/canais/pedidos/separacao/pdf", { body: { pedido_ids: ids! }, parseAs: "blob" }));
      return { blob, nome: nomeDoCabecalho(response.headers, "separacao.pdf") };
    },
    onSuccess: ({ blob, nome }) => abrirParaImprimirEtiqueta(blob, nome),
    onError: (e) => toast(msgErro(e)),
  });
}
