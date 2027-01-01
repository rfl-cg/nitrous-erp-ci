// A conferência «a assinatura ainda vale?» do Modo vendedor (VC-07), sem React, sem `session` e sem rede, para carregar no Node (teste de unidade, TEST-94).
// Saiu de `assinatura.ts` sem mudar nada; `assinatura.ts` a reexporta, então nenhum import de fora mudou.
import type { AssinaturaCampo } from "./carrinho";
import { hashDocumento, type DocumentoCampo } from "./hash";

/** A assinatura só vale para o documento exatamente como foi assinado. */
export const assinaturaValida = (r: DocumentoCampo & { assinatura?: AssinaturaCampo }) => !!r.assinatura && r.assinatura.hash === hashDocumento(r);
/** Existe, mas o pedido mudou depois: pede assinar de novo. */
export const assinaturaAlterada = (r: DocumentoCampo & { assinatura?: AssinaturaCampo }) => !!r.assinatura && !assinaturaValida(r);

/** LX-11: a foto é da fachada de um cliente. Trocado o cliente do pedido, ela sai do aparelho (o traço fica: o hash já pede assinar de novo). */
export const assinaturaNoCliente = (a: AssinaturaCampo | undefined, antes?: string, agora?: string): AssinaturaCampo | undefined => (a?.foto && antes !== agora ? { ...a, foto: undefined } : a);

/** O sistema recusou a foto e não a assinatura: campo `foto` (imagem ruim, ou versão do servidor que ainda não o tem) ou envio grande demais. */
export const recusouAFoto = (status: number, campos: Record<string, string>) => status === 413 || (status === 422 && "foto" in campos);
