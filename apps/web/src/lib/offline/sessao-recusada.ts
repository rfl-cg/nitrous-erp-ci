// SESSAO-CAMPO-2: o servidor encerrou a sessão (401/403) com o Modo vendedor aberto. A marca vale para esta carga da página: a fila para
// (nada sai com a sessão que outra aba abrir, talvez de outra pessoa) e a tela oferece entrar de novo. Só o login nesta aba a tira.
import { criarArmazem, useArmazem } from "../store-externo.ts";

const armazem = criarArmazem(false);

/** A renovação respondeu «sessão acabada» de verdade (rede caída, 429, 5xx e um 500 qualquer não contam) com o campo aberto. */
export const recusaDaSessao = (status: number, noCampo: boolean): boolean => noCampo && (status === 401 || status === 403);

/** A tela avisa só com sinal: sem ele nada muda (o aviso de «Sem sinal» segue como sempre). */
export const mostrarAvisoDeSessao = (recusada: boolean, online: boolean): boolean => recusada && online;

export const marcarSessaoRecusada = (sim: boolean) => armazem.definir(sim);
export const sessaoRecusada = armazem.obter;
export const useSessaoRecusada = () => useArmazem(armazem);
