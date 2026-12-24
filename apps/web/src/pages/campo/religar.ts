// Troca de cliente provisório por cliente do sistema (VC-08): o rascunho (ou o carrinho) que apontava para o cadastro feito sem sinal passa a apontar para o real.
import { assinaturaValida } from "./assinatura";
import type { RascunhoCampo } from "./carrinho";
import type { ClienteCampo } from "./cliente";
import { hashDocumento } from "./hash";

/**
 * O rascunho com o cliente trocado, ou `null` se ele não é daquele cliente. A assinatura que valia continua valendo: o documento é o
 * mesmo para quem assinou (a pessoa que o vendedor cadastrou), só o identificador interno mudou, então o hash é refeito.
 */
export function religar(r: RascunhoCampo, deId: string, para: ClienteCampo, aviso?: string): RascunhoCampo | null {
  if (r.cliente?.id !== deId) return null;
  const valia = assinaturaValida(r);
  const novo: RascunhoCampo = { ...r, cliente: para, aviso: aviso ?? r.aviso };
  if (valia && novo.assinatura) novo.assinatura = { ...novo.assinatura, hash: hashDocumento(novo) };
  return novo;
}
