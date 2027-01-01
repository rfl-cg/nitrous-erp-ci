import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { api, useCan } from "../../lib/session";
import { Tabs } from "../../ui/ui";
import type { OpcoesAviso } from "../../lib/query-client";
import "../estoque/estoque.css";
import "../vendas/vendas.css";
import "./fiscal.css";
import { paraInputDataHora } from "../../lib/datas";

export { dataBRd, hoje, periodoDoMes, PeriodoPicker, VazioPeriodo, type Periodo } from "../estoque/comum";
export { Selo, SELO_COM_ALERTA, seloNota, STATUS_NOTA } from "../../ui/SeloNota";

export type Modelo = 55 | 65;
export type Nota = Schemas["NotaFiscal"];
export type NotaResumo = Schemas["NotaResumo"];
export type NotaInput = Schemas["NotaInput"];
export type Destinatario = Schemas["NotaDestinatario"];
export type LocalNota = Schemas["NotaLocal"];
export type Transporte = Schemas["NotaTransporte"];
export type Grupo = Schemas["GrupoTributacao"];
export type Regra = Schemas["RegraTributacao"];
export type Natureza = Schemas["NaturezaOperacao"];
export type Intermediador = Schemas["Intermediador"];

/** Atendimentos (indPres) em que existe o indicador de intermediador (NT 2020.006, MOC B25c-10 e B25c-20): 1, 2, 3, 4 e 9; proibido em 0 e 5. */
export const atendimentoComIntermediador = (presenca: string | number) => ["1", "2", "3", "4", "9"].includes(String(presenca));

/** NF-e (55) e NFC-e (65) usam as mesmas telas; o que muda está aqui. */
export const MODELO = {
  55: { api: "/fiscal/nfe", rota: "/fiscal/nfe", nome: "NF-e", titulo: "NF-e", plural: "NF-e", artigo: "a" },
  65: { api: "/fiscal/nfce", rota: "/fiscal/nfce", nome: "NFC-e", titulo: "Notas do consumidor", plural: "NFC-e", artigo: "a" },
} as const;

export const SITUACAO_COMPRA: Record<string, { nome: string; cor: string }> = {
  recebida: { nome: "Recebida", cor: "cinza" },
  ciencia: { nome: "Ciência", cor: "azul" },
  confirmada: { nome: "Confirmada", cor: "verde" },
  desconhecida: { nome: "Desconhecida", cor: "vermelho" },
  nao_realizada: { nome: "Não realizada", cor: "amarelo" },
};

/** Abas do módulo Fiscal (as mesmas opções do submenu do dock). */
export function FiscalTabs() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const nav = useNavigate();
  const can = useCan();
  const items = [
    { value: "/fiscal/nfe", label: "Notas de produtos", perm: "fiscal.notas.ver" },
    { value: "/fiscal/nfse", label: "Notas de serviços", perm: "fiscal.nfse.ver" },
    { value: "/fiscal/nfce", label: "Notas do consumidor", perm: "fiscal.notas.ver" },
    { value: "/fiscal/mdfe", label: "MDF-e", perm: "fiscal.mdfe.ver" },
    { value: "/fiscal/auxiliares", label: "Impostos e certificado", perm: "fiscal.auxiliares.ver" },
  ].filter((i) => can(i.perm));
  if (items.length === 0) return null;
  const atual = items.find((i) => path.startsWith(i.value))?.value ?? items[0].value;
  return <Tabs className="reveal" items={items} value={atual} onChange={(v) => nav({ to: v })} />;
}

/** `sempreAtual`: busca de novo ao abrir, mesmo com cópia recente no cache (a tela de configurações edita o que lê). */
export const useConfigFiscal = (lojaId?: string, sempreAtual = false, opcoes?: OpcoesAviso) =>
  useQuery({
    ...opcoes,
    queryKey: ["fiscal-config", lojaId ?? ""],
    queryFn: () => api.call(api.client.GET("/fiscal/config", { params: { query: { loja_id: lojaId } } })),
    staleTime: 30_000,
    refetchOnMount: sempreAtual ? "always" : true,
  });
export { useGruposTrib, useNaturezas } from "../../lib/listas-apoio";

export const useIntermediadores = (ativo = true, opcoes?: OpcoesAviso) =>
  useQuery({ ...opcoes, queryKey: ["fiscal-intermediadores"], enabled: ativo, queryFn: () => api.call(api.client.GET("/fiscal/intermediadores", { params: { query: { per_page: 500 } } })).then((r) => r.items), staleTime: 30_000 });

// UX-51: o aviso de «não carregou» das opções fiscais é o `ErroApoio` de ui/ErroCarregar, com os nomes de lib/nomes-apoio.

// ---------- Listas de opções ----------
const op = (m: Record<string, string>) => Object.entries(m).map(([value, label]) => ({ value, label: `${value} — ${label}` }));

export const CST_ICMS = op({
  "00": "Tributada integralmente",
  "10": "Tributada com cobrança de ICMS por substituição tributária",
  "20": "Com redução de base de cálculo",
  "30": "Isenta ou não tributada, com cobrança de ST",
  "40": "Isenta",
  "41": "Não tributada",
  "50": "Suspensão",
  "51": "Diferimento",
  "60": "ICMS cobrado anteriormente por substituição tributária",
  "70": "Com redução de base e cobrança de ST",
  "90": "Outras",
});
export const CSOSN_ICMS = op({
  "101": "Tributada pelo Simples com permissão de crédito",
  "102": "Tributada pelo Simples sem permissão de crédito",
  "103": "Isenção do ICMS no Simples para faixa de receita bruta",
  "201": "Com permissão de crédito e com cobrança de ST",
  "202": "Sem permissão de crédito e com cobrança de ST",
  "203": "Isenção para faixa de receita bruta e com cobrança de ST",
  "300": "Imune",
  "400": "Não tributada pelo Simples Nacional",
  "500": "ICMS cobrado anteriormente por ST (substituído)",
  "900": "Outros",
});
export const CST_IPI = [{ value: "", label: "Não usar" }].concat(
  op({
    "00": "Entrada com recuperação de crédito",
    "01": "Entrada tributada com alíquota zero",
    "02": "Entrada isenta",
    "03": "Entrada não tributada",
    "04": "Entrada imune",
    "05": "Entrada com suspensão",
    "49": "Outras entradas",
    "50": "Saída tributada",
    "51": "Saída tributável com alíquota zero",
    "52": "Saída isenta",
    "53": "Saída não tributada",
    "54": "Saída imune",
    "55": "Saída com suspensão",
    "99": "Outras saídas",
  }),
);
export const CST_PISCOFINS = op({
  "01": "Operação tributável (alíquota normal)",
  "02": "Operação tributável (alíquota diferenciada)",
  "03": "Operação tributável (por unidade de medida)",
  "04": "Tributável monofásica (alíquota zero)",
  "05": "Tributável por substituição tributária",
  "06": "Tributável a alíquota zero",
  "07": "Isenta da contribuição",
  "08": "Sem incidência da contribuição",
  "09": "Com suspensão da contribuição",
  "49": "Outras operações de saída",
  "50": "Crédito: operação com direito a crédito (receita tributada)",
  "51": "Crédito: receita não tributada no mercado interno",
  "52": "Crédito: receita de exportação",
  "53": "Crédito: receitas tributadas e não tributadas",
  "54": "Crédito: receitas tributadas e de exportação",
  "55": "Crédito: receitas não tributadas e de exportação",
  "56": "Crédito: receitas tributadas, não tributadas e de exportação",
  "60": "Crédito presumido: receita tributada",
  "61": "Crédito presumido: receita não tributada",
  "62": "Crédito presumido: exportação",
  "63": "Crédito presumido: tributadas e não tributadas",
  "64": "Crédito presumido: tributadas e exportação",
  "65": "Crédito presumido: não tributadas e exportação",
  "66": "Crédito presumido: tributadas, não tributadas e exportação",
  "67": "Crédito presumido: outras operações",
  "70": "Aquisição sem direito a crédito",
  "71": "Aquisição com isenção",
  "72": "Aquisição com suspensão",
  "73": "Aquisição a alíquota zero",
  "74": "Aquisição sem incidência",
  "75": "Aquisição por substituição tributária",
  "98": "Outras operações de entrada",
  "99": "Outras operações",
});
export const CST_IBSCBS = op({
  "000": "Tributação integral",
  "010": "Tributação com alíquotas uniformes",
  "011": "Tributação com alíquotas uniformes reduzidas",
  "200": "Alíquota zero",
  "210": "Alíquota reduzida",
  "220": "Alíquota fixa",
  "221": "Alíquota fixa proporcional",
  "222": "Redução de base de cálculo",
  "400": "Isenção",
  "410": "Imunidade e não incidência",
  "510": "Diferimento",
  "550": "Suspensão",
  "620": "Tributação monofásica",
  "800": "Transferência de crédito",
  "810": "Ajustes",
  "820": "Tributação em declaração de regime específico",
});

// Atividade do Simples (cAtivSN, NT 2026.005): configuração da loja e escolha por item na nota.
export const ATIVIDADES_SN = [
  { value: "", label: "Não informado" },
  { value: "01", label: "01 · Revenda de mercadorias ou industrializados" },
  { value: "02", label: "02 · Outros bens, sem ICMS" },
  { value: "03", label: "03 · Zona Franca de Manaus, industrialização incentivada" },
  { value: "04", label: "04 · Zona Franca de Manaus, industrialização incentivada" },
  {
    value: "90",
    label: "90 · Operações não tributáveis (devolução, transferência, remessa)",
    labelResumo: "90 · Operações não tributáveis",
  },
];

export const FINALIDADES = [
  { value: "1", label: "NF-e normal" },
  { value: "2", label: "NF-e complementar" },
  { value: "3", label: "NF-e de ajuste" },
  { value: "4", label: "Devolução de mercadoria" },
];
export const ATENDIMENTOS = [
  { value: "0", label: "Não se aplica" },
  { value: "1", label: "Operação presencial" },
  { value: "2", label: "Operação pela internet" },
  { value: "3", label: "Operação por teleatendimento" },
  { value: "4", label: "Entrega em domicílio" },
  { value: "5", label: "Presencial, fora do estabelecimento" },
  { value: "9", label: "Outros" },
];
export const DESTINOS = [
  { value: "1", label: "Operação interna" },
  { value: "2", label: "Operação interestadual" },
  { value: "3", label: "Operação com exterior" },
];
export const FRETES: { v: number; t: string; s: string }[] = [
  { v: 9, t: "Sem frete", s: "Sem transporte da mercadoria" },
  { v: 0, t: "Remetente (CIF)", s: "Frete por conta do remetente" },
  { v: 1, t: "Destinatário (FOB)", s: "Frete por conta do destinatário" },
  { v: 2, t: "Terceiros", s: "Frete por conta de terceiros" },
  { v: 3, t: "Próprio do remetente", s: "Veículo do remetente" },
  { v: 4, t: "Próprio do destinatário", s: "Veículo do destinatário" },
];
export const INDICADORES_IE = [
  { value: "1", label: "Contribuinte ICMS" },
  { value: "2", label: "Contribuinte isento de inscrição" },
  { value: "9", label: "Não contribuinte" },
];
export const REGIMES = [
  { value: "1", label: "Simples Nacional" },
  { value: "2", label: "Simples Nacional (excesso de sublimite)" },
  { value: "3", label: "Regime normal" },
];
export const PADROES_NATUREZA = [
  { value: "", label: "Sem padrão" },
  { value: "venda", label: "Venda" },
  { value: "venda_contribuinte", label: "Venda a contribuinte" },
  { value: "cupom_fiscal", label: "Cupom fiscal (NFC-e)" },
  { value: "compra", label: "Compra" },
  { value: "transferencia", label: "Transferência entre lojas" },
  { value: "devolucao", label: "Devolução de venda" },
  { value: "devolucao_compra", label: "Devolução de compra" },
];

export const rotuloPadrao = (p?: string | null) => PADROES_NATUREZA.find((x) => x.value === p)?.label ?? "";

/** Valor monetário vindo da API (ponto) em número, para somas na tela. */
export const num = (s?: string | number | null) => Number(s ?? 0) || 0;

/** "2026-11-08T14:30:00Z" → valor de <input type="datetime-local"> no horário de Brasília. */
export { paraInputDataHora };

/** O ambiente nas perguntas de envio à Sefaz no celular. Sem a informação, diz que não sabe: nunca supõe um. */
export const fraseAmbiente = (ambiente?: number | null) =>
  ambiente === 1 ? "Ambiente: Produção." : ambiente === 2 ? "Ambiente: Homologação (sem valor fiscal)." : "Ambiente não identificado: a informação não foi carregada.";

/** O ambiente de um lote: quando se misturam, quantas notas há em cada um. */
export function fraseAmbientes(ambientes: (number | undefined)[]) {
  if (new Set(ambientes).size <= 1) return fraseAmbiente(ambientes[0]);
  const em = (a: number) => ambientes.filter((x) => x === a).length;
  const [producao, homologacao] = [em(1), em(2)];
  const outras = ambientes.length - producao - homologacao;
  return `Ambientes: ${[producao && `${producao} em Produção`, homologacao && `${homologacao} em Homologação`, outras && `${outras} não identificado`].filter(Boolean).join(", ")}.`;
}

export const JA_EMITIDA = "Esta nota já foi emitida e não pode ser editada.";
/** Por que a nota de devolução não se duplica (lista e página da nota). */
export const dicaDuplicarDevolucao = "Use a devolução registrada para gerar ou consultar a NF-e vinculada.";
