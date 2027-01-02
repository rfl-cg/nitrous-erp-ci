import { ehProblema } from "@nitrous/api-client";
import { useRef } from "react";
import { statusDe } from "./erro.ts";
import { novoId } from "./id.ts";

/** O servidor recusou de vez (4xx, fora prazo, chamada ainda em andamento e excesso de chamadas): o próximo envio é outro pedido. */
export function recusaDefinitiva(e: unknown) {
  const s = statusDe(e);
  return s !== undefined && s >= 400 && s < 500 && s !== 408 && s !== 429 && s !== 409;
}

// TROCA-LOJA-63B: o 409 «salva em outra loja» só vira um segundo registro por decisão da pessoa. Quem faz a pergunta é a casca do app
// (lib/loja-da-tela.ts); sem ela, a recusa segue para a tela como qualquer outra.
let perguntarOutro: (detalhe: string) => Promise<boolean> = async () => false;
export const aoSalvarEmOutraLoja = (fn: typeof perguntarOutro) => void (perguntarOutro = fn);

/**
 * ROB-19: uma `Idempotency-Key` por intenção. A chave nasce na primeira tentativa e vale para as seguintes (o segundo toque, ou o
 * reenvio depois de a rede cair com a resposta já perdida): o servidor devolve a resposta original, sem baixar, transferir ou lançar
 * de novo. A chave troca depois de sucesso, de erro 4xx (o servidor recusou: é outro pedido) ou quando o conteúdo mudou (a mesma
 * chave com outro corpo daria 422). Falha de rede e 5xx mantêm a chave.
 */
export function criarIntencao() {
  let chave: string | null = null;
  let assinatura = "";
  async function executar<R>(corpo: unknown, enviar: (chave: string) => Promise<R>): Promise<R> {
    const atual = JSON.stringify(corpo ?? null);
    if (chave === null || atual !== assinatura) {
      chave = novoId();
      assinatura = atual;
    }
    try {
      const r = await enviar(chave);
      chave = null;
      assinatura = "";
      return r;
    } catch (e) {
      if (ehProblema(e, "salva-em-outra-loja") && (await perguntarOutro((e as Error).message))) {
        chave = null;
        return executar(corpo, enviar);
      }
      if (recusaDefinitiva(e)) {
        chave = null;
        assinatura = "";
      }
      throw e;
    }
  }
  executar.limpar = () => {
    chave = null;
    assinatura = "";
  };
  return executar;
}

/** A intenção de um formulário ou modal: criada na abertura (o componente monta), a mesma enquanto ele ficar aberto. */
export function useIntencao() {
  const ref = useRef<ReturnType<typeof criarIntencao> | undefined>(undefined);
  ref.current ??= criarIntencao();
  return ref.current;
}

/** O cabeçalho no formato do cliente da API: `params: { header: cabecalhoIdempotencia(chave) }`. */
export const cabecalhoIdempotencia = (chave: string) => ({ "Idempotency-Key": chave }) as const;
