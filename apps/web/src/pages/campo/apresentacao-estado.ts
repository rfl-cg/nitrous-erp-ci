/**
 * Trava da apresentação ao cliente (VC-10), fora do React: o roteador e o `CampoLayout` a leem; só a saída segurada a solta. Fica na
 * sessão da aba: recarregar, «voltar» para uma página carregada antes ou digitar um endereço do sistema não a perdem.
 */
import { apagar, gravar, ler } from "../../lib/armazenamento";

const CHAVE = "apresentacao-cliente";
let memoria = false; // sem armazenamento (cookies bloqueados), a trava vale enquanto a página não recarregar

export const estadoApresentacao = {
  get ativa(): boolean {
    return memoria || ler("sessao", CHAVE) === "1";
  },
  set ativa(v: boolean) {
    memoria = v;
    if (v) gravar("sessao", CHAVE, "1");
    else apagar("sessao", CHAVE);
  },
};
