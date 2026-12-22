// Motor de sincronização do Modo vendedor (LX-00a, ampliado no VC-08): enquanto o campo está aberto, mantém o aparelho em dia
// (catálogo, clientes, formas e regras) e sobe a fila, no começo, quando o sinal volta, quando entra item novo, de tempos em tempos
// e quando um item da fila chega a hora de tentar de novo. A ordem importa: primeiro o que o aparelho aprende (o catálogo novo é o que
// confere se algum preço mudou), depois a fila.
import { useCallback, useEffect, useRef } from "react";
import type { Escopo } from "./armazem";
import { metaCatalogo, type ResultadoSync } from "./catalogo";
import { sincronizarCatalogoDoServidor, sincronizarClientesDoServidor } from "./buscas-api";
import { aoEnfileirar, filaCampo, enviarHttp, type Enviador } from "./fila";
import { aquecerLeituras } from "./leituras";
import { aoFicarOnline, aoVoltarOnline, lerRede, marcarUltimaSync } from "./rede";

const A_CADA_MS = 5 * 60_000;

export type OpcoesMotor = {
  /** Quem sobe cada item da fila (o campo traz o de cliente e pedido). Padrão: o HTTP simples do LX-00a. */
  enviador?: Enviador;
  /** Funcionário ligado ao usuário: a carteira de clientes que o aparelho guarda. */
  funcionarioId?: string;
  /** Tem permissão de ver entregas: o aparelho guarda as cargas do entregador (LX-07). */
  entregas?: boolean;
};

/** Liga o motor para um dono (usuário + loja). Devolve `sincronizarAgora`, o botão de atualizar do topo: erro de rede sobe para a tela avisar. */
export function useMotorCampo(escopo: Escopo | undefined, opcoes: OpcoesMotor = {}) {
  const chave = escopo ? `${escopo.user_id}:${escopo.loja_id}` : "";
  const ref = useRef(escopo);
  ref.current = escopo;
  const op = useRef(opcoes);
  op.current = opcoes;

  const aprender = async (e: Escopo) => {
    // melhor-esforço: rodada de fundo; falhou (sem sinal ou servidor), o aparelho segue com o catálogo guardado; sem sinal o topo mostra a hora da última sincronização e o botão «Atualizar» mostra o erro; a próxima rodada tenta de novo
    await sincronizarCatalogoDoServidor(e).catch(() => undefined);
    // melhor-esforço: idem, a carteira de clientes do aparelho segue como estava
    await sincronizarClientesDoServidor(e, op.current.funcionarioId).catch(() => undefined);
    await aquecerLeituras(e);
    // melhor-esforço: idem, as cargas do entregador seguem as do aparelho (nada é gravado pela metade: a troca é por item)
    if (op.current.entregas) await import("./entregas").then((m) => m.sincronizarEntregas(e)).catch(() => undefined);
  };

  const sincronizarAgora = useCallback(async (): Promise<ResultadoSync | undefined> => {
    const e = ref.current;
    if (!e) return undefined;
    const r = await sincronizarCatalogoDoServidor(e);
    // melhor-esforço: quem avisa é o catálogo (a linha de cima lança e o botão «Atualizar» mostra o erro); a carteira de clientes segue a do aparelho até a próxima rodada
    await sincronizarClientesDoServidor(e, op.current.funcionarioId).catch(() => undefined);
    void aquecerLeituras(e);
    // melhor-esforço: o botão «Atualizar» já tem o resultado do catálogo; se a rodada da fila lançar (aparelho sem leitura), nada sai da fila e o contador do topo segue mostrando os pendentes
    void filaCampo(e).processar(op.current.enviador ?? enviarHttp).catch(() => undefined);
    return r;
  }, []);

  useEffect(() => {
    const e = ref.current;
    if (!e) return;
    let vivo = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const rodar = async () => {
      if (timer) clearTimeout(timer);
      if (!vivo) return;
      if (lerRede().online) {
        await aprender(e);
        // trocou de pessoa ou de loja enquanto aprendia: o enviador de agora é o do dono novo, que não serve à fila deste
        if (!vivo) return;
        // melhor-esforço: nada sai da fila antes de o servidor confirmar, então um erro inesperado aqui não perde item; o contador «na fila» do topo segue mostrando os pendentes e a próxima rodada tenta de novo
        await filaCampo(e).processar(op.current.enviador ?? enviarHttp).catch(() => undefined);
      }
      if (!vivo) return;
      // a fila pode ter ficado esperando o recuo: acorda na hora certa (e no máximo em 5 min, para o delta)
      // melhor-esforço: só agenda a próxima rodada; se não conseguiu ler a fila, volta ao ritmo de 5 min
      const proxima = await filaCampo(e).proximaTentativa().catch(() => null);
      const espera = proxima ? Math.min(A_CADA_MS, Math.max(1_000, proxima - Date.now())) : A_CADA_MS;
      timer = setTimeout(() => void rodar(), espera);
    };
    // a hora do último catálogo aparece no topo mesmo antes da primeira rodada (e sem sinal)
    void metaCatalogo(e).ler().then((m) => vivo && m && marcarUltimaSync(m.baixado_em));
    void rodar();
    const solta = aoVoltarOnline(() => void rodar());
    // o sinal também volta sem o evento do navegador (Wi-Fi sem internet que se recupera: quem percebe é a sonda): sobe a fila do mesmo jeito
    const soltaRede = aoFicarOnline(() => void rodar());
    // entrou item novo (um «Enviar ao sistema» que não passou): tenta já, se houver sinal, ou marca a hora do recuo
    // melhor-esforço: o item já está gravado na fila (o `enfileirar` só avisa depois de guardar); se esta tentativa imediata falhar, o contador do topo mostra o pendente e a próxima rodada tenta
    const novo = aoEnfileirar(() => void (lerRede().online ? filaCampo(e).processar(op.current.enviador ?? enviarHttp).catch(() => undefined) : undefined));
    return () => {
      vivo = false;
      if (timer) clearTimeout(timer);
      solta();
      soltaRede();
      novo();
    };
  }, [chave]);

  return { sincronizarAgora };
}
