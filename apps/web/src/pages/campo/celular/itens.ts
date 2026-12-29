// A folha «Itens do pedido» abre do carrinho de qualquer tela do novo pedido no celular (CEL-05); quem a desenha é o `CampoLayout`.
import { criarArmazem } from "../../../lib/store-externo";

export const itensAbertos = criarArmazem(false);
export const abrirItens = () => itensAbertos.definir(true);
export const fecharItens = () => itensAbertos.definir(false);
