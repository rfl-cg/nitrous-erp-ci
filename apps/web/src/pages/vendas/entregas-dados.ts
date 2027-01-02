// Hooks e consultas compartilhados de Vendas › Entregas (`/vendas/entregas`, LX-07).
// Usados por `Entregas.tsx` (computador/tablet) e `EntregasGestorCelular.tsx` (celular, CEL-07).
// Cada consulta sai num gancho próprio (`return useQuery`) para o tratamento de erro ser conferido em cada tela (QUAL-20).
import type { Schemas } from "@nitrous/api-client";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { FUSO_BRASILIA, hojeISO } from "../../lib/datas";
import { brl, horaBR } from "../../lib/format";
import { cabecalhoIdempotencia, useIntencao } from "../../lib/idempotencia";
import { numeroAte } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { useConfirm, useToast } from "../../ui/ui";
import { somaDias } from "./comum";
import { useVisaoEntregas } from "./quadro-visao";

export type CargaGestor = Schemas["CargaEntrega"];
export type ParadaGestor = Schemas["ParadaEntrega"];
export type VendaElegivel = Schemas["VendaElegivelEntrega"];
export type VistaPrazoEntrega = "hoje" | "proximas" | "sem" | "todas" | "intervalo";
export type OrdemVendasEntrega = "bairro" | "cidade" | "prazo" | "numero";

export const horaEntregasGestor = (iso?: string | null) => horaBR(iso, { tz: FUSO_BRASILIA, vazio: "" });

// DUP-245: rótulo de texto corrido (não sai de toLowerCase)
export const FORMA_RECEBIMENTO_TEXTO: Record<string, string> = { dinheiro: "dinheiro", pix: "Pix", cartao: "cartão", nao_recebi: "não recebeu" };

export const useEntregasListaQuery = (dia: string) =>
  useQuery({
    queryKey: ["/entregas", dia],
    queryFn: () => api.call(api.client.GET("/entregas", { params: { query: { dia: dia || undefined, per_page: 100 } } })),
    placeholderData: keepPreviousData,
    refetchInterval: 30_000,
  });

export const useCargaDetalheQuery = (id: string | null) =>
  useQuery({
    queryKey: ["/entregas", id],
    enabled: !!id,
    queryFn: () => api.call(api.client.GET("/entregas/{id}", { params: { path: { id: id! } } })),
    refetchInterval: 20_000,
  });

export type FiltroElegiveis = {
  hoje_atrasados?: true;
  prazo_de?: string;
  prazo_ate?: string;
  sem_prazo?: true;
  ordem: OrdemVendasEntrega;
};

export const useElegiveisGestorQuery = (filtro: FiltroElegiveis) =>
  useQuery({
    queryKey: ["/entregas/elegiveis", filtro],
    queryFn: () => api.call(api.client.GET("/entregas/elegiveis", { params: { query: { ...filtro, per_page: 200 } } })),
    placeholderData: keepPreviousData,
  });

export const useEntregasConfigQuery = () =>
  useQuery({ queryKey: ["/entregas/config"], queryFn: () => api.call(api.client.GET("/entregas/config")) });

export const useSituacoesPedidoQuery = () =>
  useQuery({ queryKey: ["/situacoes-pedido"], queryFn: () => api.call(api.client.GET("/situacoes-pedido")) });

export const useContasBancariasQuery = () =>
  useQuery({ queryKey: ["/financeiro/contas-bancarias"], queryFn: () => api.call(api.client.GET("/financeiro/contas-bancarias")) });

export function useEntregasGestorEstado() {
  const can = useCan();
  const qc = useQueryClient();
  // O dia e a carga aberta ficam acima das duas vistas: girar o aparelho não fecha o detalhe nem o MDF-e em emissão.
  const [dia, setDia] = useEstadoDaTela("entregas:dia", hojeISO);
  const [aberta, setAberta] = useEstadoDaTela<string | null>("entregas:aberta", null);
  const [nova, setNova] = useState(false);
  const [montarDia, setMontarDia] = useState(false);
  const [config, setConfig] = useState(false);
  const [visao, setVisao] = useVisaoEntregas();
  const invalidar = () => void qc.invalidateQueries({ queryKey: ["/entregas"] });
  return { can, dia, setDia, aberta, setAberta, nova, setNova, montarDia, setMontarDia, config, setConfig, visao, setVisao, invalidar };
}

export function useCargaAcoes(id: string | null, c: CargaGestor | undefined) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [prova, setProva] = useState<ParadaGestor | null>(null);
  const refrescar = (nova: CargaGestor) => {
    qc.setQueryData(["/entregas", id], nova);
    void qc.invalidateQueries({ queryKey: ["/entregas"], exact: false });
  };
  const executar = useMutation({
    mutationFn: (f: () => Promise<CargaGestor>) => f(),
    onSuccess: refrescar,
    onError: (e: Error) => toast(e.message || "Não foi possível concluir.", "erro"),
  });
  const mover = (p: ParadaGestor, d: -1 | 1) => {
    if (!c) return;
    const ids = c.paradas.map((x) => x.id);
    const i = ids.indexOf(p.id);
    const j = i + d;
    if (j < 0 || j >= ids.length) return;
    [ids[i], ids[j]] = [ids[j]!, ids[i]!];
    executar.mutate(() => api.call(api.client.PUT("/entregas/{id}/rota", { params: { path: { id: c.id } }, body: { paradas: ids } })));
  };
  const desfazer = async (p: ParadaGestor) => {
    if (!c) return;
    if (!(await confirm("Desfazer esta entrega?", `Estorna o recebimento de ${brl(p.valor_recebido)}, se houve, e devolve a venda à situação anterior. A parada volta para a rota.`, "Desfazer", true))) return;
    executar.mutate(() => api.call(api.client.POST("/entregas/{id}/paradas/{parada_id}/desfazer", { params: { path: { id: c.id, parada_id: p.id } } })));
  };
  const cancelar = async () => {
    if (!c || !(await confirm("Cancelar a carga?", "As vendas podem ser incluídas em outra carga.", "Cancelar carga", true))) return;
    executar.mutate(() => api.call(api.client.POST("/entregas/{id}/cancelar", { params: { path: { id: c.id } } })));
  };
  const reprocessar = (p: ParadaGestor) => {
    if (!c) return;
    executar.mutate(() => api.call(api.client.POST("/entregas/{id}/paradas/{parada_id}/reprocessar", { params: { path: { id: c.id, parada_id: p.id } } })));
  };
  const otimizar = useMutation({
    mutationFn: (cid: string) => api.call(api.client.POST("/entregas/{id}/otimizar", { params: { path: { id: cid } } })),
    onSuccess: (nova) => {
      refrescar(nova);
      toast(nova.rota?.km != null ? `Rota otimizada: ${numeroAte(nova.rota.km, 3)} km` : "Rota otimizada");
    },
    onError: (e: Error) => toast(e.message || "Não foi possível otimizar a rota.", "erro"),
  });
  const aberta = !!(c && c.status !== "concluida" && c.status !== "cancelada");
  const emAberto = c ? c.paradas.filter((p) => p.status !== "entregue" && p.status !== "nao_entregue").length : 0;
  const podeRota = can("vendas.entregas.criar|vendas.entregas.editar");
  return { can, toast, prova, setProva, mover, desfazer, cancelar, reprocessar, otimizar, aberta, emAberto, podeRota, confirmNode: node };
}

export function montarFiltroElegiveis(vista: VistaPrazoEntrega, de: string, ate: string, ordem: OrdemVendasEntrega): FiltroElegiveis {
  const dia = hojeISO();
  return {
    hoje_atrasados: vista === "hoje" || undefined,
    prazo_de: vista === "proximas" ? somaDias(dia, 1) : vista === "intervalo" && de ? de : undefined,
    prazo_ate: vista === "intervalo" && ate ? ate : undefined,
    sem_prazo: vista === "sem" || undefined,
    ordem,
  };
}

export function agruparVendasElegiveis(itens: VendaElegivel[], ordem: OrdemVendasEntrega) {
  const grupos: { chave: string; titulo: string; vendas: VendaElegivel[] }[] = [];
  for (const v of itens) {
    const chave = ordem === "cidade" ? v.cidade : ordem === "bairro" ? v.bairro : "";
    const titulo = ordem === "cidade" ? [v.cidade || "Sem cidade", v.bairro].filter(Boolean).join(" · ") : ordem === "bairro" ? v.bairro || "Sem bairro" : "";
    const chaveG = ordem === "cidade" ? `${v.cidade}|${v.bairro}` : chave;
    const ult = grupos[grupos.length - 1];
    if (ult && ult.chave === chaveG) ult.vendas.push(v);
    else grupos.push({ chave: chaveG, titulo, vendas: [v] });
  }
  return grupos;
}

export function useNovaCargaGestorEstado(onCriada: (id: string) => void) {
  const toast = useToast();
  const [escolhidas, setEscolhidas] = useState<Record<string, VendaElegivel>>({});
  const [receber, setReceber] = useState<Record<string, boolean>>({});
  const [entregador, setEntregador] = useState("");
  const [obs, setObs] = useState("");
  const [salvando, setSalvando] = useState(false);
  const enviar = useIntencao();
  const [vista, setVista] = useState<VistaPrazoEntrega>("hoje");
  const [de, setDe] = useState("");
  const [ate, setAte] = useState("");
  const [ordem, setOrdem] = useState<OrdemVendasEntrega>("bairro");
  const filtro = montarFiltroElegiveis(vista, de, ate, ordem);
  const marcadas = Object.values(escolhidas);

  const alternar = (v: VendaElegivel, on: boolean) =>
    setEscolhidas((a) => {
      const n = { ...a };
      if (on) n[v.pedido_id] = v;
      else delete n[v.pedido_id];
      return n;
    });
  const alternarGrupo = (vs: VendaElegivel[], on: boolean) =>
    setEscolhidas((a) => {
      const n = { ...a };
      for (const v of vs) {
        if (on) n[v.pedido_id] = v;
        else delete n[v.pedido_id];
      }
      return n;
    });

  const criar = async () => {
    setSalvando(true);
    try {
      const body = { entregador_id: entregador, observacao: obs || undefined, paradas: marcadas.map((v) => ({ pedido_id: v.pedido_id, receber: receber[v.pedido_id] ?? Number(v.a_receber_sugerido) > 0 })) };
      const c = await enviar(body, (chave) => api.call(api.client.POST("/entregas", { params: { header: cabecalhoIdempotencia(chave) }, body })));
      toast(`Carga nº ${c.numero} montada`);
      onCriada(c.id);
    } catch (e) {
      toast((e as Error).message || "Não foi possível montar a carga.", "erro");
    } finally {
      setSalvando(false);
    }
  };

  return { escolhidas, setEscolhidas, receber, setReceber, entregador, setEntregador, obs, setObs, salvando, vista, setVista, de, setDe, ate, setAte, ordem, setOrdem, filtro, marcadas, alternar, alternarGrupo, criar };
}

export function useSalvarConfigEntregas(atualSit: string, atualCaixas: Record<string, string>, onFechar: () => void) {
  const toast = useToast();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () =>
      api.call(api.client.PUT("/entregas/config", { body: { situacao_entregue_id: atualSit || undefined, entregadores: Object.entries(atualCaixas).filter(([, c]) => c).map(([funcionario_id, conta_id]) => ({ funcionario_id, conta_id })) } })),
    onSuccess: () => {
      toast("Configuração das entregas salva");
      void qc.invalidateQueries({ queryKey: ["/entregas/config"] });
      onFechar();
    },
    onError: (e: Error) => toast(e.message || "Não foi possível salvar.", "erro"),
  });
}
