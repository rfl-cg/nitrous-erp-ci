// Regras, consultas e ações compartilhadas de Pedidos dos canais (computador, tablet e celular — CEL-08).
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { msgErro } from "../../lib/erro";
import { api } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { POR_PAGINA, type Conta, type Pedido } from "./comum";

export const FILTROS_PEDIDOS_CANAIS = [
  { v: "", t: "Todos" },
  { v: "pendentes", t: "Com pendência" },
  { v: "sem_nota", t: "A faturar" },
  { v: "nota_autorizada", t: "Nota emitida" },
  { v: "enviados", t: "Enviados ao canal" },
  { v: "com_erro", t: "Com erro" },
  { v: "cancelados", t: "Cancelados" },
] as const;

export type FiltroPedidoCanal = (typeof FILTROS_PEDIDOS_CANAIS)[number]["v"];

export const PENDENCIA_ACAO: Record<string, string> = {
  sem_itens: "Os itens deste pedido ainda não foram recebidos do canal.",
  item_sem_vinculo: "Um item do pedido ainda não está vinculado a um produto do Nitrous.",
  cliente: "Não foi possível cadastrar o comprador.",
  situacao: "A situação de venda selecionada para este status não pôde ser aplicada.",
  estoque: "Saldo insuficiente para baixar o estoque deste pedido.",
  financeiro: "Não foi possível gerar o financeiro do pedido.",
  total: "O canal não permitiu confirmar o valor líquido do pedido (desconto sem valor). Confira o pedido no canal antes de emitir a nota.",
};

export const pedidoElegivelNfe = (p: Pedido) =>
  Boolean(p.pedido_id && !p.pendencia && p.status_canal !== "cancelado" && (p.nfe === "sem_nota" || p.nfe === "erro"));

export function usePedidosCanaisQuery(filtro: FiltroPedidoCanal, q: string, conta: string, pagina: number, ativo: boolean) {
  return useQuery({
    queryKey: ["canais", "pedidos", filtro, q, conta, pagina],
    enabled: ativo,
    queryFn: () =>
      api.call(
        api.client.GET("/canais/pedidos", {
          params: { query: { filtro: filtro || undefined, busca: q || undefined, conta_id: conta || undefined, page: pagina, per_page: POR_PAGINA } },
        }),
      ),
    placeholderData: keepPreviousData,
    refetchInterval: 20_000,
  });
}

export function useDetalhePedidoCanalQuery(alvo: string | null) {
  return useQuery({
    queryKey: ["canais", "pedido", alvo],
    enabled: Boolean(alvo),
    queryFn: () => api.call(api.client.GET("/canais/pedidos/{id}", { params: { path: { id: alvo! } } })),
    refetchInterval: (s) => (s.state.data?.nfe === "em_andamento" ? 2000 : false),
  });
}

export function useLoteNfeCanalQuery(id: string | null) {
  return useQuery({
    queryKey: ["canais", "lote", id],
    enabled: Boolean(id),
    queryFn: () => api.call(api.client.GET("/fiscal/notas-lote/{id}", { params: { path: { id: id! } } })),
    refetchInterval: (s) => (s.state.data && ["pendente", "executando"].includes(s.state.data.status) ? 1200 : false),
  });
}

export function useImportarPedidosCanais(contas: readonly Conta[], conta: string) {
  const toast = useToast();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () =>
      Promise.all(
        contas
          .filter((c) => c.situacao === "conectada" && (!conta || c.id === conta))
          .map((c) => api.call(api.client.POST("/canais/pedidos/importar", { body: { conta_id: c.id } }))),
      ),
    onSuccess: () => {
      toast("Consulta de pedidos solicitada. Os novos serão recebidos em instantes.");
      qc.invalidateQueries({ queryKey: ["canais"] });
    },
    onError: (e) => toast(msgErro(e)),
  });
}

export function useAcoesPedidoCanal() {
  const toast = useToast();
  const qc = useQueryClient();
  const tentar = useMutation({
    mutationFn: (x: Pedido) => api.call(api.client.POST("/canais/pedidos/importar", { body: { conta_id: x.conta_id, ext_pedido_id: x.ext_pedido_id } })),
    onSuccess: () => {
      toast("Nova tentativa na fila. O pedido é atualizado em instantes.");
      qc.invalidateQueries({ queryKey: ["canais"] });
    },
    onError: (e) => toast(msgErro(e)),
  });
  const reenviar = useMutation({
    mutationFn: (x: Pedido) => api.call(api.client.POST("/canais/pedidos/{id}/enviar-nfe", { params: { path: { id: x.id } } })),
    onSuccess: () => {
      toast("Envio da NF-e ao canal na fila.");
      qc.invalidateQueries({ queryKey: ["canais"] });
    },
    onError: (e) => toast(msgErro(e)),
  });
  return { tentar, reenviar };
}
