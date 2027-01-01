// ROB-109: as duas gravações em segundo plano dos rascunhos guardados (`guardados.ts`) que ninguém pediu e que antes jogavam fora o `false` do
// `gravarLocal` (aparelho sem espaço, sem IndexedDB, transação abortada). Arquivo sem React nem sessão, para o teste de node carregá-lo.
import { exigirGravado } from "../../lib/offline/armazem-erro";
import { gravarLocal, mudarLocal } from "../../lib/offline/armazem";
import type { RascunhoCampo } from "./carrinho";

type Gravar = (chave: string, valor: unknown) => Promise<boolean>;

/**
 * Ao abrir a lista, um «enviando» sem envio em curso (o app fechou no meio) volta a «pronto»: o reenvio repete a mesma chave. A lista em
 * memória mostra `volta` na hora; `gravado` diz se o aparelho também guardou. Se NÃO guardou, o disco segue «enviando», e isso é seguro e se
 * corrige sozinho: nada se perde, e a próxima abertura da lista repete a mesma volta (`destinoNoCarregar`); mandar o pedido antes disso grava
 * «enviando» de novo de qualquer jeito. Por isso nenhum aviso: a pessoa não fez nada e não há o que ela possa fazer.
 */
export function voltarAPronto(r: RascunhoCampo, chave: string, gravar: Gravar = gravarLocal): { volta: RascunhoCampo; gravado: Promise<boolean> } {
  const volta: RascunhoCampo = { ...r, estado: "pronto" };
  // melhor-esforço: o `gravarLocal` já não lança; se um gravador lançar, vale como «não guardou»
  return { volta, gravado: gravar(chave, volta).catch(() => false) };
}

/**
 * Troca o cliente provisório pelo do sistema nos rascunhos guardados (VC-08). Só o que o aparelho gravou chega à lista em memória (`aoGravar`):
 * assim a memória nunca mostra um cliente que o disco não tem. Se alguma gravação falhar, as outras seguem e, no fim, lança `ArmazemIndisponivel`:
 * quem chama (o envio do cliente da fila) NÃO dá o cadastro por ligado, o item fica na fila e a próxima rodada repete a troca, que é idempotente
 * (o rascunho já trocado não é mais do cliente provisório). Sem isso o rascunho ficaria com o `tmp-…` para sempre e iria para «precisa de revisão».
 */
export async function religarTodos(
  todos: Array<RascunhoCampo | null | undefined>,
  trocar: (r: RascunhoCampo) => RascunhoCampo | null,
  chave: (r: RascunhoCampo) => string,
  aoGravar: (novo: RascunhoCampo) => void,
  gravar: Gravar = gravarLocal,
): Promise<void> {
  let falhou = false;
  for (const r of todos) {
    const novo = r && Array.isArray(r.linhas) ? trocar(r) : null;
    if (!novo) continue;
    if (await gravar(chave(novo), novo)) aoGravar(novo);
    else falhou = true;
  }
  exigirGravado(!falhou, "o pedido");
}

/** A cópia que a tela tem. `soNaTela`: o aparelho não conseguiu gravá-la (sem espaço), então o disco está atrás dela. */
export type NaTela = { copia?: RascunhoCampo; soNaTela: boolean };

/**
 * Muda um rascunho numa transação só: `f` recebe o que vale agora e devolve o que gravar, ou `null` para não mexer (descartado, mudado).
 * Vale o que está no aparelho; a cópia da tela só quando o disco está atrás dela ou não dá para lê-lo (sem armazém).
 */
export async function mudarRascunho(
  chave: string,
  f: (atual: RascunhoCampo | undefined) => RascunhoCampo | null,
  tela: () => NaTela,
  mudar: typeof mudarLocal = mudarLocal,
): Promise<{ novo: RascunhoCampo | null; gravou: boolean }> {
  let novo: RascunhoCampo | null = null;
  let leu = false;
  const gravou = await mudar<RascunhoCampo>(chave, (disco) => {
    leu = true;
    const t = tela();
    return (novo = f(t.soNaTela && t.copia ? t.copia : disco)) ?? undefined; // lista ainda não carregada: vale o disco
  });
  if (!leu) novo = f(tela().copia);
  return { novo, gravou };
}
