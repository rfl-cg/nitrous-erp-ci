// SESSAO-CAMPO-2: o servidor encerrou a sessão (401/403) com o Modo vendedor aberto. A marca vale para esta carga da página: a fila para
// (nada sai com a sessão que outra aba abrir, talvez de outra pessoa) e a tela oferece entrar de novo. Só o login nesta aba a tira.
import { criarArmazem, useArmazem } from "../store-externo.ts";

const armazem = criarArmazem(false);

/** A renovação respondeu «sessão acabada» de verdade (rede caída, 429, 5xx e um 500 qualquer não contam) com o campo aberto. */
export const recusaDaSessao = (status: number, noCampo: boolean): boolean => noCampo && (status === 401 || status === 403);

/** A tela avisa só com sinal: sem ele nada muda (o aviso de «Sem sinal» segue como sempre). */
export const mostrarAvisoDeSessao = (recusada: boolean, online: boolean): boolean => recusada && online;

// De quem são os dados do campo abertos nesta aba. O cookie de renovação é um só por navegador: outra aba pode entrar com outra pessoa (de
// outra empresa; cada usuário é de uma só), e nada desta aba pode subir nem ser gravado em nome dela.
let dono: string | undefined;
let outra = false;

export const donoDoCampo = () => dono;
export const definirDono = (userId: string | undefined) => void (dono = userId ?? dono);
/**
 * O dono que o aparelho guarda, para abrir sem sinal. Outra aba pode ter gravado lá outra pessoa com esta aberta: aqui o dono não troca
 * (senão o token dela passaria a ser aceito e a fila desta aba subiria na empresa dela). `false`: o que está no aparelho é de outra pessoa.
 */
export function adotarDonoDoAparelho(userId: string | undefined): boolean {
  if (dono && userId && userId !== dono) return false;
  definirDono(userId);
  return true;
}
/** A renovação trouxe a sessão de outra pessoa (a marca de recusada está posta e a tela fica). */
export const outraPessoaEntrou = () => outra;

export function marcarSessaoRecusada(sim: boolean) {
  if (!sim) outra = false;
  armazem.definir(sim);
}

/** Sair ou entrar nesta aba: esquece o dono e as marcas. */
export function esquecerSessaoDoCampo() {
  dono = undefined;
  marcarSessaoRecusada(false);
}

/** O `sub` do access token (JWT): de quem é a sessão que acabou de chegar, sem outra consulta ao servidor. */
export function donoDoToken(token: string): string | undefined {
  try {
    const sub = (JSON.parse(atob(token.split(".")[1]!.replace(/-/g, "+").replace(/_/g, "/"))) as { sub?: unknown }).sub;
    return typeof sub === "string" && sub ? sub : undefined;
  } catch {
    return undefined; // token que não dá para ler: não há o que comparar (o servidor segue conferindo o cabeçalho do dono)
  }
}

/** Token recém-renovado: `false` com o campo aberto quando é de outra pessoa (não deve ser usado); senão passa a valer o dono dele. */
export function aceitarToken(token: string, noCampo: boolean): boolean {
  const de = donoDoToken(token);
  if (noCampo && dono && de && de !== dono) {
    outra = true;
    armazem.definir(true);
    return false;
  }
  definirDono(de);
  return true;
}
export const sessaoRecusada = armazem.obter;
export const useSessaoRecusada = () => useArmazem(armazem);
