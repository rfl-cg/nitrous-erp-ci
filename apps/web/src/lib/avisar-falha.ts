import { msgErro } from "./erro.ts";

/**
 * ROB-86: núcleo do `useAvisarFalha` (`ui/useAvisarFalha.ts`), sem React, para o teste de node (o mesmo desenho do `rodarUmaVez`).
 * Devolve a ação embrulhada: ela roda `acao` e, se rejeitar (ou lançar de forma síncrona), chama `avisar(msgErro(e, padrao))` e NÃO relança.
 * `msgErro` (lib/erro.ts) escolhe o texto: a mensagem (ou o primeiro campo inválido) da API, o «Sem conexão…» da rede caída ou o `padrao`.
 * O fluxo de sucesso não muda: o que a ação faz depois do `await` (invalidar, avisar o sucesso) só acontece quando ela não falha.
 */
export function avisarFalha<A extends unknown[]>(acao: (...a: A) => Promise<void> | void, padrao: string, avisar: (mensagem: string) => void): (...a: A) => Promise<void> {
  return async (...a: A) => {
    try {
      await acao(...a);
    } catch (e) {
      avisar(msgErro(e, padrao));
    }
  };
}
