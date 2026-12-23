// ROB-105: a gravação em segundo plano do pedido em andamento (`carrinho.ts`). O `gravarLocal` devolve `false` quando o aparelho não guarda
// (sem IndexedDB, cota cheia, transação abortada); aqui o resultado deixa de ser jogado fora: vira o aviso `naoGuardado`, que liga na primeira
// falha, só avisa de novo depois de uma gravação que deu certo e desliga nela. Arquivo sem React nem sessão, para o teste de node carregá-lo.
import { gravarLocal } from "../../lib/offline/armazem";

type Gravar = (chave: string, valor: unknown) => Promise<boolean>;

/**
 * `aoMudar(naoGuardado)` só é chamado quando o aviso troca de valor (nunca a cada gravação). O resultado de uma gravação mais velha
 * que outra já pedida é ignorado: valem a última gravação e o que ela devolveu.
 */
export function criarGravadorDoRascunho(aoMudar: (naoGuardado: boolean) => void, gravar: Gravar = gravarLocal) {
  let pedidos = 0;
  let naoGuardado = false;
  const definir = (v: boolean) => {
    if (v === naoGuardado) return;
    naoGuardado = v;
    aoMudar(v);
  };
  return {
    /** Grava em segundo plano; falhar liga o aviso, dar certo desliga. Nunca lança. */
    async gravar(chave: string, valor: unknown): Promise<void> {
      const meu = ++pedidos;
      // melhor-esforço: o `gravarLocal` já não lança; se um gravador lançar, vale como «não guardou» e liga o aviso (não some)
      const ok = await gravar(chave, valor).catch(() => false);
      if (meu === pedidos) definir(!ok);
    },
    /** O pedido deixou de existir (descartado, outra pessoa ou loja): não há o que avisar. Uma gravação ainda em voo deixa de valer. */
    zerar() {
      pedidos++;
      definir(false);
    },
  };
}

/**
 * ROB-109: a faixa do pedido («este aparelho não conseguiu guardar o pedido») só aparece quando o aparelho TEM onde guardar e a gravação falhou
 * (cota cheia, transação abortada). Num aparelho sem IndexedDB o cabeçalho do campo já diz «Este aparelho não guarda dados» (`campo-sem-armazem`):
 * as duas faixas juntas seriam o mesmo aviso em dobro. `semArmazem` `null` (ainda respondendo) também esconde, para a faixa não piscar.
 */
export const faixaNaoGuardadoVisivel = (naoGuardado: boolean, semArmazem: boolean | null): boolean => naoGuardado && semArmazem === false;
