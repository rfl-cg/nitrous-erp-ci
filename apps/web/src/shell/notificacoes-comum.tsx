import type { Schemas } from "@nitrous/api-client";
import { ArrowUUpLeft, At, Calculator, CalendarBlank, ClipboardText, Clock, CurrencyDollar, Info, Megaphone, Package, Plugs, Receipt, SealCheck, ShieldWarning, Sparkle, Ticket, Truck } from "@phosphor-icons/react";
import type { ReactNode } from "react";
import { diasCorridos, haTempo } from "../lib/datas";

export type Notificacao = Schemas["Notificacao"];

export const CATEGORIAS: { value: Notificacao["categoria"]; label: string }[] = [
  { value: "fiscal", label: "Fiscal" },
  { value: "estoque", label: "Estoque" },
  { value: "financeiro", label: "Financeiro" },
  { value: "compras", label: "Compras" },
  { value: "vendas", label: "Vendas" },
  { value: "sistema", label: "Sistema" },
  { value: "agenda", label: "Agenda" },
  { value: "comunicados", label: "Comunicados" },
];

export const IMPORTANCIAS: { value: Notificacao["importancia"]; label: string }[] = [
  { value: "critica", label: "Crítica" },
  { value: "atencao", label: "Atenção" },
  { value: "info", label: "Informação" },
];

export const rotuloCategoria = (c: string) => CATEGORIAS.find((x) => x.value === c)?.label ?? c;

/** O ícone diz o assunto do aviso; a cor (tom) diz a importância. */
export function iconeDoAviso(aviso: string): ReactNode {
  switch (aviso) {
    case "webhook_desligado":
    case "integracao_reconectar":
      return <Plugs className="ic" />;
    case "nota_rejeitada":
      return <Receipt className="ic" />;
    case "certificado_vencendo":
      return <ShieldWarning className="ic" />;
    case "teste_terminando":
      return <Clock className="ic" />;
    case "nota_compra_recebida":
    case "consulta_notas_falhando":
    case "consulta_notas_voltou":
      return <Truck className="ic" />;
    case "conta_vencendo":
    case "conta_vencida":
      return <Clock className="ic" />;
    case "boleto_pago":
    case "cheque_bom_para":
      return <CurrencyDollar className="ic" />;
    case "estoque_minimo":
    case "lista_espera_chegou":
      return <Package className="ic" />;
    case "devolucao_registrada":
      return <ArrowUUpLeft className="ic" />;
    case "pendencia_contador":
      return <Calculator className="ic" />;
    case "vale_vencendo":
      return <Ticket className="ic" />;
    case "aprovacao_pedida":
      return <ClipboardText className="ic" />;
    case "aprovacao_decidida":
      return <SealCheck className="ic" />;
    case "mencao":
      return <At className="ic" />;
    case "comunicado":
      return <Megaphone className="ic" />;
    case "agenda_lembrete":
    case "relatorio_agendado":
      return <CalendarBlank className="ic" />;
    case "resumo_diario":
      return <Sparkle className="ic" />;
    default:
      return <Info className="ic" />;
  }
}

export const tomDoAviso = (n: Pick<Notificacao, "importancia" | "aviso">) => (n.importancia === "critica" ? "err" : n.importancia === "atencao" ? "warn" : n.aviso === "boleto_pago" ? "ok" : "info");

/** «há 12 min», «há 2 h», «ontem 17:05» ou «16/11 10:40». */
export const quando = (iso: string, agora = new Date()) => haTempo(iso, { depoisDe: "ontem", arredonda: "baixo", agora });

/** Grupo do dia na lista: Hoje, Ontem, Esta semana (até 7 dias) ou Mais antigas. */
export function grupoDoDia(iso: string, agora = new Date()): string {
  const dias = diasCorridos(iso, agora);
  if (dias <= 0) return "Hoje";
  if (dias === 1) return "Ontem";
  if (dias < 7) return "Esta semana";
  return "Mais antigas";
}

export const aviso = (n: Notificacao) => [quando(n.ocorrida_em), rotuloCategoria(n.categoria), n.loja_nome || "Todas as lojas"];

export function Meta({ n }: { n: Notificacao }) {
  return (
    <small className="ni-meta">
      {aviso(n).map((p, i) => (
        <span key={i}>{p}</span>
      ))}
    </small>
  );
}

/** O corpo de um aviso: ícone, título, texto e meta. Quem usa põe o botão ou o link em volta. */
export function CorpoAviso({ n }: { n: Notificacao }) {
  return (
    <>
      <span className={`ni-ic t-${tomDoAviso(n)}`} aria-hidden>
        {iconeDoAviso(n.aviso)}
      </span>
      <span className="ni-b">
        <b>{n.titulo}</b>
        {n.texto && <span className="tx">{n.texto}</span>}
        <Meta n={n} />
      </span>
      {!n.lida && <i className="dt" aria-label="Não lida" />}
    </>
  );
}
