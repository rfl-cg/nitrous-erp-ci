// Hooks e constantes compartilhados de Vendas › CRM de campo (`/vendas/crm-campo`).
// Usados por `CrmCampo.tsx` (computador/tablet) e `CrmCampoCelular.tsx` (celular, CEL-07).
import type { Schemas } from "@nitrous/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { capitalizar, dataCurta, fmtDiaSemanaMes, hojeISO, intervaloDaSemana, NOMES_DIA_SEMANA, NOMES_DIA_SEMANA_CURTO, somaDias } from "../../lib/datas";
import { useDebouncedValor, usePaginaQueReinicia } from "../../lib/debounce";
import { msgErroSimples } from "../../lib/erro";
import { api, useCan } from "../../lib/session";
import { useToast } from "../../ui/ui";

export type DiaRoteiro = Schemas["DiaRoteiro"];
export type ParadaRoteiro = Schemas["ParadaRoteiro"];
export type VendedorCobertura = Schemas["PositivacaoVendedor"];
export type PeriodoCobertura = "semana" | "30" | "mes";

export const segundaDe = (s: string) => intervaloDaSemana(1, s).de;
export const rotuloSemana = (de: string, ate: string) => `${dataCurta(de)} a ${dataCurta(ate)}`;
export const diaSem = (s: string) => NOMES_DIA_SEMANA_CURTO[new Date(`${s}T12:00:00`).getDay()]!;
export const diaLongo = (s: string) => fmtDiaSemanaMes(`${s}T12:00:00`, "long");
export const FREQ_OPCOES = [{ value: "semanal", label: "Semanal" }, { value: "quinzenal", label: "Quinzenal" }, { value: "mensal", label: "Mensal" }];
export const DIAS_SEMANA_OPCOES = [1, 2, 3, 4, 5, 6].map((d) => ({ value: String(d), label: capitalizar(NOMES_DIA_SEMANA[d]) }));
export const capTexto = (s: string) => (s ? s[0]!.toUpperCase() + s.slice(1) : "");
export const tomCobertura = (pct: number): "ok" | "w" => (pct >= 75 ? "ok" : "w");

export const intervaloDe = (p: PeriodoCobertura) => {
  const hoje = hojeISO();
  if (p === "semana") return { de: segundaDe(hoje), ate: hoje };
  if (p === "mes") return { de: `${hoje.slice(0, 8)}01`, ate: hoje };
  return { de: somaDias(hoje, -30), ate: hoje };
};

export const useCrmConfig = () => useQuery({ queryKey: ["rotas-visita", "config"], queryFn: () => api.call(api.client.GET("/rotas-visita/config")), staleTime: 60_000 });

export const useRoteiroQuery = (vend: string, semana: string) =>
  useQuery({ queryKey: ["crm", "roteiro", vend, semana], enabled: !!vend, queryFn: () => api.call(api.client.GET("/crm-campo/roteiro", { params: { query: { vendedor_id: vend, semana } } })) });

export const usePositivacaoQuery = (de: string, ate: string, sc: number, sv: number, vend: string) =>
  useQuery({ queryKey: ["crm", "positivacao", de, ate, sc, sv, vend], queryFn: () => api.call(api.client.GET("/crm-campo/positivacao", { params: { query: { de, ate, sem_compra_dias: sc, sem_visita_dias: sv, vendedor_id: vend || undefined } } })) });

export const useNaoCobertosQuery = (de: string, ate: string, sc: number, sv: number, vend: string, situacao: "nao_cobertos" | "sem_visita" | "sem_compra", pag: number) =>
  useQuery({ queryKey: ["crm", "nao-cobertos", de, ate, sc, sv, vend, situacao, pag], queryFn: () => api.call(api.client.GET("/crm-campo/positivacao/clientes", { params: { query: { de, ate, sem_compra_dias: sc, sem_visita_dias: sv, vendedor_id: vend || undefined, situacao, page: pag, per_page: 10 } } })) });

export const useFrequenciasQuery = (vend: string, busca: string, sem: boolean, pag: number) =>
  useQuery({ queryKey: ["crm", "frequencias", vend, busca, sem, pag], queryFn: () => api.call(api.client.GET("/crm-campo/frequencias", { params: { query: { vendedor_id: vend || undefined, q: busca || undefined, sem_frequencia: sem, page: pag, per_page: 15 } } })) });

export function selecionarDiaRoteiro(diasRaw: DiaRoteiro[] | undefined, diaSel: string) {
  const dias = diasRaw ?? [];
  const diaAtivo = dias.some((d) => d.data === diaSel) ? diaSel : (dias.find((d) => d.data === hojeISO())?.data ?? dias[0]?.data ?? diaSel);
  const dia: DiaRoteiro | undefined = dias.find((d) => d.data === diaAtivo);
  return { dias, diaAtivo, dia };
}

export function kpisCobertura(
  eq:
    | {
        positivados_pct: number;
        positivados: number;
        carteira: number;
        visitados_pct: number;
        visitados: number;
        sem_visita: number;
        sem_compra: number;
        visitas_curtas: number;
      }
    | undefined,
  sc: number,
  sv: number,
) {
  if (!eq) return [];
  return [
    { l: "Carteira positivada", v: `${eq.positivados_pct}%`, m: `${eq.positivados} de ${eq.carteira} clientes`, w: eq.positivados_pct, t: tomCobertura(eq.positivados_pct), id: "positivada" },
    { l: "Carteira visitada", v: `${eq.visitados_pct}%`, m: `${eq.visitados} de ${eq.carteira} clientes`, w: eq.visitados_pct, t: tomCobertura(eq.visitados_pct), id: "visitada" },
    { l: `Sem visita há ${sv}+ dias`, v: String(eq.sem_visita), m: "clientes da carteira", id: "sem-visita" },
    { l: `Sem compra há ${sc}+ dias`, v: String(eq.sem_compra), m: `${eq.visitas_curtas} ${eq.visitas_curtas === 1 ? "visita curta" : "visitas curtas"} no período`, id: "sem-compra" },
  ];
}

export function useRoteiroGestor() {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const [vend, setVend] = useState("");
  const [semana, setSemana] = useState(segundaDe(hojeISO()));
  const [diaSel, setDiaSel] = useState(hojeISO());
  const [ver, setVer] = useState<{ id: string; nome: string } | null>(null);
  const [adicionar, setAdicionar] = useState<string | null>(null);
  const atualizar = () => void qc.invalidateQueries({ queryKey: ["crm"] });
  const gerar = useMutation({
    mutationFn: () => api.call(api.client.POST("/crm-campo/roteiro/gerar", { body: { vendedor_id: vend, semana } })),
    onSuccess: (r) => {
      toast(r.incluidas + r.roladas === 0 ? "O roteiro já está atualizado" : `${r.incluidas} ${r.incluidas === 1 ? "visita incluída" : "visitas incluídas"} · ${r.roladas} ${r.roladas === 1 ? "atrasada rolou" : "atrasadas rolaram"} para hoje`);
      atualizar();
    },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  const ordenar = useMutation({
    mutationFn: (v: { rota: string; ids: string[] }) => api.call(api.client.PUT("/crm-campo/roteiro/{rota_id}/ordem", { params: { path: { rota_id: v.rota } }, body: { cliente_ids: v.ids } })),
    onSuccess: atualizar,
    onError: (e) => { toast(msgErroSimples(e), "erro"); atualizar(); },
  });
  const otimizar = useMutation({
    mutationFn: (rota: string) => api.call(api.client.POST("/crm-campo/roteiro/{rota_id}/otimizar", { params: { path: { rota_id: rota } } })),
    onSuccess: () => { toast("Visitas na melhor ordem do mapa"); atualizar(); },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  const editar = can("rotas.editar");
  return { vend, setVend, semana, setSemana, diaSel, setDiaSel, ver, setVer, adicionar, setAdicionar, gerar, ordenar, otimizar, editar };
}

export function useCoberturaGestor(aoAgendar: () => void) {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const [periodo, setPeriodo] = useState<PeriodoCobertura>("30");
  const [semCompra, setSemCompra] = useState("45");
  const [semVisita, setSemVisita] = useState("30");
  const [situacao, setSituacao] = useState<"nao_cobertos" | "sem_visita" | "sem_compra">("sem_compra");
  const [pag, setPag] = useState(1);
  const [vend, setVend] = useState("");
  const { de, ate } = intervaloDe(periodo);
  const sc = Math.max(1, Number(semCompra) || 45);
  const sv = Math.max(1, Number(semVisita) || 30);
  const agendar = useMutation({
    mutationFn: (c: Schemas["ClienteNaoCoberto"]) => {
      let d = somaDias(hojeISO(), 1);
      while ([0, 6].includes(new Date(`${d}T12:00:00`).getDay())) d = somaDias(d, 1);
      return api.call(api.client.POST("/crm-campo/roteiro/adicionar", { body: { vendedor_id: c.vendedor.id, data: d, cliente_id: c.cliente_id, posicao: "melhor" } }));
    },
    onSuccess: (r) => {
      toast(`Visita incluída no roteiro de ${diaLongo(r.data)}`);
      void qc.invalidateQueries({ queryKey: ["crm"] });
      aoAgendar();
    },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  return { can, periodo, setPeriodo, semCompra, setSemCompra, semVisita, setSemVisita, situacao, setSituacao, pag, setPag, vend, setVend, de, ate, sc, sv, agendar };
}

export function useFrequenciasGestor() {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const [vend, setVend] = useState("");
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q.trim(), 250);
  const [sem, setSem] = useState(false);
  const [pag, setPag] = usePaginaQueReinicia(busca);
  const editar = can("rotas.editar");
  const salvar = useMutation({
    mutationFn: (v: { id: string; frequencia: "semanal" | "quinzenal" | "mensal" | ""; dia?: number | null }) =>
      v.frequencia
        ? api.call(api.client.PUT("/crm-campo/clientes/{cliente_id}/frequencia", { params: { path: { cliente_id: v.id } }, body: { frequencia: v.frequencia, dia_semana: v.dia ?? undefined } }))
        : api.call(api.client.DELETE("/crm-campo/clientes/{cliente_id}/frequencia", { params: { path: { cliente_id: v.id } } })),
    onSettled: () => void qc.invalidateQueries({ queryKey: ["crm", "frequencias"] }),
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  const aplicar = useMutation({
    mutationFn: () => api.call(api.client.POST("/crm-campo/frequencias/aplicar-sugestoes", { body: { vendedor_id: vend } })),
    onSuccess: (r) => {
      toast(r.aplicadas === 0 ? "Todos os clientes já têm frequência" : `${r.aplicadas} ${r.aplicadas === 1 ? "cliente recebeu" : "clientes receberam"} a frequência sugerida`);
      void qc.invalidateQueries({ queryKey: ["crm"] });
    },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  return { vend, setVend, q, setQ, busca, sem, setSem, pag, setPag, editar, salvar, aplicar };
}
