import { hojeISO } from "../../lib/datas.ts";

/** O prazo de um pedido de dados em palavras (o último dia vem do servidor; aqui só se conta quantos dias faltam até ele). */
export function situacaoDoPrazo(p: { prazo_em: string; entregue_em?: string | null }, hoje: string = hojeISO()): { selo: string; tom: "ok" | "wait" | "cancel"; texto: string } {
  if (p.entregue_em) return { selo: "Entregue", tom: "ok", texto: "entregue" };
  const dias = Math.round((Date.parse(p.prazo_em) - Date.parse(hoje)) / 86_400_000);
  if (dias < 0) return { selo: "Atrasado", tom: "cancel", texto: dias === -1 ? "vencido há 1 dia" : `vencido há ${-dias} dias` };
  return { selo: "A entregar", tom: "wait", texto: dias === 0 ? "vence hoje" : dias === 1 ? "falta 1 dia" : `faltam ${dias} dias` };
}
