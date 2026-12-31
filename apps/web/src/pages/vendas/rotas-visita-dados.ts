// Hooks e utilitários compartilhados de Vendas › Rotas de visita (`/vendas/rotas-visita`, LX-05).
// Usados por `RotasVisita.tsx` (computador/tablet) e `RotasVisitaCelular.tsx` (celular, CEL-07).
import type { Schemas } from "@nitrous/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { fmtDiaHora, fmtDiaSemanaMes, fmtHora, somaDias } from "../../lib/datas";
import { rotuloMotivo } from "../../lib/entregas-rotulos";
import { msgErroSimples } from "../../lib/erro";
import { digits } from "../../lib/format";
import { distanciaCurta } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { dataIsoValida } from "../../lib/validacao";
import type { PontoMapa } from "../../ui/Mapa";
import { useAvisarFalha } from "../../ui/useAvisarFalha";
import { useConfirm, useToast } from "../../ui/ui";
import { hoje as hojeISO } from "./comum";

export type RotaVisitaResumo = Schemas["RotaVisitaResumo"];
export type RotaVisitaDet = Schemas["RotaVisita"];
export type VisitaReg = Schemas["VisitaRegistro"];
export type ClienteRota = Schemas["ClienteParaRota"];
export type ConfigRotas = Schemas["ConfigRotasVisita"];
export type EscolhidoRota = { id: string; nome: string; bairro: string; cidade: string; lat?: number | null; lng?: number | null; origem: string; minutos: number };

export const diaCurtoRota = (iso: string) => fmtDiaSemanaMes(`${iso}T12:00:00`, "short");
export const horaVisita = (iso: string) => fmtHora(iso);

/** Total da ordem montada: distância e tempo já somado ao das visitas; «(estimativa)» quando a distância é em linha reta.
 *  `null` enquanto a ordem não foi calculada. */
export function tempoRotaTexto(km: { km: number; min: number; provedor: string } | null, paradas: { minutos: number }[]) {
  if (!km) return null;
  const total = km.min + paradas.reduce((s, c) => s + c.minutos, 0);
  return `${km.km.toFixed(0)} km · ${Math.floor(total / 60)}h${String(total % 60).padStart(2, "0")} com as visitas${km.provedor === "proximidade" ? " (estimativa)" : ""}`;
}
export const quandoVisita = (iso: string) => fmtDiaHora(iso);
export const erroRota = (e: unknown) => msgErroSimples(e, "Não foi possível concluir.");

export const useRotasConfig = () => useQuery({ queryKey: ["rotas-visita", "config"], queryFn: () => api.call(api.client.GET("/rotas-visita/config")), staleTime: 60_000 });

export const useRotasDiaQuery = (data: string) =>
  useQuery({ queryKey: ["rotas-visita", "lista", data], queryFn: () => api.callTruncada(api.client.GET("/rotas-visita", { params: { query: { de: data, ate: data } } })), refetchInterval: 60_000 });

export const useRotaDetalheQuery = (id: string | undefined) =>
  useQuery({ queryKey: ["rotas-visita", "rota", id], enabled: !!id, queryFn: () => api.call(api.client.GET("/rotas-visita/{id}", { params: { path: { id: id! } } })), refetchInterval: 60_000 });

export const useVisitasContestadasQuery = (vend: string, situacao: "pendentes" | "decididas", de: string) =>
  useQuery({ queryKey: ["rotas-visita", "visitas", vend, situacao, de], queryFn: () => api.call(api.client.GET("/rotas-visita/visitas", { params: { query: { vendedor_id: vend || undefined, situacao, de } } })) });

export const useClientesParaRotaQuery = (vend: string, q: string, bairro: string, semCompra: boolean, risco: boolean) =>
  useQuery({
    queryKey: ["rotas-visita", "clientes", vend, q, bairro, semCompra, risco],
    enabled: !!vend,
    queryFn: () => api.call(api.client.GET("/rotas-visita/clientes", { params: { query: { vendedor_id: vend, q: q || undefined, bairro: bairro || undefined, sem_compra_dias: semCompra ? 30 : undefined, em_risco: risco || undefined, per_page: 200 } } })),
  });

export const useRotasSemanaQuery = (de: string) =>
  useQuery({ queryKey: ["rotas-visita", "lista", "semana", de], queryFn: () => api.call(api.client.GET("/rotas-visita", { params: { query: { de, ate: somaDias(de, 13) } } })) });

export function totaisRotasDia(itens: RotaVisitaResumo[]) {
  return itens.reduce((a, r) => ({ p: a.p + r.cumprimento.paradas, v: a.v + r.cumprimento.visitadas, c: a.c + r.cumprimento.contestadas, n: a.n + r.cumprimento.pedidos, val: a.val + Number(r.cumprimento.valor) }), { p: 0, v: 0, c: 0, n: 0, val: 0 });
}

export function detalheDaVisita(v: VisitaReg): string {
  const ped = v.resultado === "pedido" ? "pedido" : `sem pedido: ${v.motivo_sem_pedido}`;
  if (v.status === "contestada") return `Contestada: ${v.motivo === "fora_do_raio" && v.distancia_m != null ? `${distanciaCurta(v.distancia_m)} do cliente` : (rotuloMotivo[v.motivo] ?? "")} · ${ped}`;
  return `Check-in a ${v.distancia_m != null ? distanciaCurta(v.distancia_m) : "—"} · ${ped}`;
}

export function useAncoraCliente(cliente: { id: string; nome: string; lat?: number | null; lng?: number | null; raio_m?: number | null } | null, visita: VisitaReg | undefined, onFechar: () => void) {
  const qc = useQueryClient();
  const toast = useToast();
  const [ponto, setPonto] = useState<PontoMapa | null>(null);
  const [raio, setRaio] = useState("");
  useEffect(() => {
    if (!cliente) return;
    setPonto(cliente.lat != null && cliente.lng != null ? { lat: cliente.lat, lng: cliente.lng } : visita?.lat != null && visita.lng != null ? { lat: visita.lat, lng: visita.lng } : null);
    setRaio(cliente.raio_m ? String(cliente.raio_m) : "");
  }, [cliente, visita]);
  const salvar = useMutation({
    mutationFn: () => api.call(api.client.PUT("/rotas-visita/ancoras/{cliente_id}", { params: { path: { cliente_id: cliente!.id } }, body: { lat: ponto!.lat, lng: ponto!.lng, raio_m: raio ? Number(raio) : undefined } })),
    onSuccess: () => {
      toast("Ponto do cliente salvo");
      void qc.invalidateQueries({ queryKey: ["rotas-visita"] });
      onFechar();
    },
    onError: (e) => toast(erroRota(e), "erro"),
  });
  return { ponto, setPonto, raio, setRaio, salvar };
}

export function useVisitasContestadas() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const [vend, setVend] = useState("");
  const [situacao, setSituacao] = useState<"pendentes" | "decididas">("pendentes");
  const [de, setDe] = useState(somaDias(hojeISO(), -30));
  const [ancora, setAncora] = useState<{ cliente: { id: string; nome: string; lat?: number | null; lng?: number | null }; visita: VisitaReg } | null>(null);
  const julgar = useMutation({
    mutationFn: (a: { id: string; decisao: "aceitar" | "manter" }) => api.call(api.client.POST("/rotas-visita/visitas/{id}/julgar", { params: { path: { id: a.id } }, body: { decisao: a.decisao } })),
    onSuccess: (_, a) => {
      toast(a.decisao === "aceitar" ? "Visita aceita" : "Visita mantida como contestada");
      void qc.invalidateQueries({ queryKey: ["rotas-visita"] });
    },
    onError: (e) => toast(erroRota(e), "erro"),
  });
  return { can, vend, setVend, situacao, setSituacao, de, setDe, ancora, setAncora, julgar };
}

export function useMontarRota(rota: RotaVisitaDet | null, onFechar: () => void) {
  const qc = useQueryClient();
  const toast = useToast();
  const [vend, setVend] = useState(rota?.vendedor.id ?? "");
  const [dia, setDia] = useState(rota?.data ?? somaDias(hojeISO(), 1));
  const [nome, setNome] = useState(rota?.nome ?? "");
  const [repetir, setRepetir] = useState(false);
  const [semanas, setSemanas] = useState(4);
  const [q, setQ] = useState("");
  const [bairro, setBairro] = useState("");
  const [semCompra, setSemCompra] = useState(false);
  const [risco, setRisco] = useState(false);
  const [escolhidos, setEscolhidos] = useState<EscolhidoRota[]>(() => (rota?.paradas ?? []).map((p) => ({ id: p.cliente_id, nome: p.nome, bairro: p.bairro, cidade: p.cidade, lat: p.lat, lng: p.lng, origem: p.ancora_origem, minutos: p.minutos })));
  const [km, setKm] = useState<{ antes: number; km: number; min: number; provedor: string } | null>(null);
  const [localizando, setLocalizando] = useState(false);
  const [ancora, setAncora] = useState<EscolhidoRota | null>(null);
  const marcados = new Set(escolhidos.map((c) => c.id));
  const alternar = (c: ClienteRota) => setEscolhidos((l) => (l.some((x) => x.id === c.id) ? l.filter((x) => x.id !== c.id) : [...l, { id: c.id, nome: c.nome, bairro: c.bairro, cidade: c.cidade, lat: c.lat, lng: c.lng, origem: c.ancora_origem, minutos: 30 }]));
  const mover = (i: number, d: number) =>
    setEscolhidos((l) => {
      const n = [...l];
      const j = i + d;
      if (j < 0 || j >= n.length) return l;
      [n[i], n[j]] = [n[j]!, n[i]!];
      return n;
    });
  const semPonto = escolhidos.filter((c) => c.lat == null);
  const avisarFalha = useAvisarFalha();
  // acao-sem-aviso:ok versão crua usada internamente por localizar; chamadas externas usam atualizarPontos
  const buscarPontos = async () => {
    const r = await api.call(api.client.GET("/rotas-visita/clientes", { params: { query: { vendedor_id: vend, per_page: 200 } } }));
    const por = new Map(r.items.map((c) => [c.id, c]));
    setEscolhidos((l) => l.map((c) => { const n = por.get(c.id); return n ? { ...c, lat: n.lat, lng: n.lng, origem: n.ancora_origem } : c; }));
    void qc.invalidateQueries({ queryKey: ["rotas-visita", "clientes"] });
  };
  const atualizarPontos = avisarFalha(buscarPontos, "Não foi possível atualizar os pontos dos clientes.");
  const localizar = async () => {
    const ids = semPonto.map((c) => c.id);
    if (!ids.length) return;
    setLocalizando(true);
    try {
      let nao = 0;
      for (let i = 0; i < ids.length; i += 15) {
        const r = await api.call(api.client.POST("/rotas-visita/ancoras/geocodificar", { body: { cliente_ids: ids.slice(i, i + 15) } }));
        nao += r.resultados.filter((x) => x.situacao !== "ok" && x.situacao !== "ja_tinha").length;
      }
      await buscarPontos();
      toast(nao ? `${nao} ${nao === 1 ? "cliente não localizado" : "clientes não localizados"} pelo endereço: marque o ponto no mapa` : "Clientes localizados no mapa", nao ? "erro" : "ok");
    } catch (e) {
      toast(erroRota(e), "erro");
    } finally {
      setLocalizando(false);
    }
  };
  const sugerir = useMutation({
    mutationFn: async () => {
      if (semPonto.length) await localizar();
      return api.call(api.client.POST("/rotas-visita/sugerir-ordem", { body: { cliente_ids: escolhidos.map((c) => c.id) } }));
    },
    onSuccess: (r) => {
      setEscolhidos((l) => r.cliente_ids.map((id) => l.find((c) => c.id === id)!).filter(Boolean));
      setKm({ antes: r.km_antes, km: r.km, min: r.minutos, provedor: r.provedor });
      toast(r.km_antes > 0 ? `Ordem sugerida: ${r.km_antes.toFixed(0)} km → ${r.km.toFixed(0)} km` : "Ordem sugerida");
    },
    onError: (e) => toast(erroRota(e), "erro"),
  });
  const salvar = useMutation({
    mutationFn: () => {
      const paradas = escolhidos.map((c) => ({ cliente_id: c.id, minutos: c.minutos }));
      if (rota) return api.call(api.client.PUT("/rotas-visita/{id}", { params: { path: { id: rota.id } }, body: { nome, paradas, km_previsto: km?.km, min_previsto: km?.min } })).then(() => ({ repetidas: [] as string[] }));
      return api.call(api.client.POST("/rotas-visita", { body: { vendedor_id: vend, data: dia, nome, paradas, repetir_semanas: repetir ? semanas : 0, km_previsto: km?.km, min_previsto: km?.min } }));
    },
    onSuccess: (r) => {
      toast(rota ? "Rota salva" : r.repetidas.length ? `Rota salva para ${diaCurtoRota(dia)} e repetida em mais ${r.repetidas.length} ${r.repetidas.length === 1 ? "semana" : "semanas"}` : `Rota salva para ${diaCurtoRota(dia)}`);
      void qc.invalidateQueries({ queryKey: ["rotas-visita"] });
      onFechar();
    },
    onError: (e) => toast(erroRota(e), "erro"),
  });
  const pronto = !!vend && escolhidos.length > 0 && dataIsoValida(dia);
  return {
    vend, setVend, dia, setDia, nome, setNome, repetir, setRepetir, semanas, setSemanas,
    q, setQ, bairro, setBairro, semCompra, setSemCompra, risco, setRisco,
    escolhidos, setEscolhidos, km, localizando, ancora, setAncora,
    marcados, alternar, mover, semPonto, atualizarPontos, localizar, sugerir, salvar, pronto,
    setSemanasTexto: (v: string) => setSemanas(Math.max(1, Math.min(12, Number(digits(v)) || 1))),
  };
}

export function useListaRotasVisita() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [montando, setMontando] = useState<{ rota: RotaVisitaDet | null } | null>(null);
  const de = hojeISO();
  const abrir = async (r: RotaVisitaResumo | null) => {
    if (!r) return setMontando({ rota: null });
    try {
      setMontando({ rota: await api.call(api.client.GET("/rotas-visita/{id}", { params: { path: { id: r.id } } })) });
    } catch (e) {
      toast(erroRota(e), "erro");
    }
  };
  const cancelar = async (r: RotaVisitaResumo) => {
    if (!(await confirm("Cancelar esta rota?", `A rota de ${r.vendedor.nome} em ${diaCurtoRota(r.data)} é removida da agenda do vendedor. As visitas realizadas permanecem no histórico.`, "Cancelar a rota", true))) return;
    try {
      await api.call(api.client.DELETE("/rotas-visita/{id}", { params: { path: { id: r.id } } }));
      toast("Rota cancelada");
      void qc.invalidateQueries({ queryKey: ["rotas-visita"] });
    } catch (e) {
      toast(erroRota(e), "erro");
    }
  };
  return { can, de, montando, setMontando, abrir, cancelar, confirmNode: node };
}

export function useAjustesRotas(cfg: ConfigRotas, onFechar: () => void) {
  const qc = useQueryClient();
  const toast = useToast();
  const [raio, setRaio] = useState(String(cfg.raio_padrao_m));
  const [prec, setPrec] = useState(String(cfg.precisao_max_m));
  const [lista, setLista] = useState(cfg.checklist.join("\n"));
  const [curta, setCurta] = useState(String(cfg.visita_curta_min));
  const salvar = useMutation({
    mutationFn: () => api.call(api.client.PUT("/rotas-visita/config", { body: { raio_padrao_m: Number(raio), precisao_max_m: Number(prec), checklist: lista.split("\n").map((s) => s.trim()).filter(Boolean), visita_curta_min: Number(curta) || undefined } })),
    onSuccess: () => {
      toast("Ajustes salvos");
      void qc.invalidateQueries({ queryKey: ["rotas-visita"] });
      onFechar();
    },
    onError: (e) => toast(erroRota(e), "erro"),
  });
  return { raio, setRaio, prec, setPrec, lista, setLista, curta, setCurta, salvar };
}
