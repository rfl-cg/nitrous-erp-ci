// Motor de sincronização do Modo vendedor (LX-00a, ampliado no VC-08): enquanto o campo está aberto, mantém o aparelho em dia
// (catálogo, clientes, formas e regras) e sobe a fila, no começo, quando o sinal volta, quando entra item novo, de tempos em tempos
// e quando um item da fila chega a hora de tentar de novo. A ordem importa: primeiro o que o aparelho aprende (o catálogo novo é o que
// confere se algum preço mudou), depois a fila.
import { useCallback, useEffect, useRef } from "react";
import type { Escopo } from "./armazem";
import { criarCiclo } from "./ciclo";
import { aoMudarSuspensao, ESPERA_SUSPENSAO_MS, envioSuspenso } from "./envio";
import { sessaoRecusada } from "./sessao-recusada";
import { metaCatalogo, type ResultadoSync } from "./catalogo";
import { sincronizarCatalogoDoServidor, sincronizarClientesDoServidor } from "./buscas-api";
import { aoEnfileirar, atrasoDaTentativa, filaCampo, enviarHttp, type Enviador } from "./fila";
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
  /** O que ficou de fora da fila e também espera para subir (as assinaturas de orçamentos já enviados). */
  depois?: () => Promise<unknown>;
};

/** Liga o motor para um dono (usuário + loja). Devolve `sincronizarAgora`, o botão de atualizar do topo: erro de rede sobe para a tela avisar. */
export function useMotorCampo(escopo: Escopo | undefined, opcoes: OpcoesMotor = {}) {
  const chave = escopo ? `${escopo.user_id}:${escopo.loja_id}` : "";
  const ref = useRef(escopo);
  ref.current = escopo;
  const op = useRef(opcoes);
  op.current = opcoes;

  // campo-54: o catálogo que falhou espera cada vez mais antes da próxima rodada de fundo (o «Atualizar» e o envio tentam na hora)
  const recuo = useRef({ falhas: 0, ate: 0 });
  const aprender = async (e: Escopo) => {
    // melhor-esforço: rodada de fundo; falhou (sem sinal ou servidor), o aparelho segue com o catálogo guardado; sem sinal o topo mostra a hora da última sincronização e o botão «Atualizar» mostra o erro; a próxima rodada tenta de novo
    if (Date.now() >= recuo.current.ate) {
      // duas rodadas ao mesmo tempo dividem o mesmo pedido: a falha dele conta uma vez só
      const falhas = recuo.current.falhas + 1;
      await sincronizarCatalogoDoServidor(e).then(
        () => (recuo.current = { falhas: 0, ate: 0 }),
        () => (recuo.current = { falhas, ate: Date.now() + atrasoDaTentativa(falhas) }),
      );
    }
    // melhor-esforço: idem, a carteira de clientes do aparelho segue como estava
    await sincronizarClientesDoServidor(e, op.current.funcionarioId).catch(() => undefined);
    await aquecerLeituras(e);
    // melhor-esforço: idem, as cargas do entregador seguem as do aparelho (nada é gravado pela metade: a troca é por item)
    if (op.current.entregas) await import("./entregas").then((m) => m.sincronizarEntregas(e)).catch(() => undefined);
  };

  const sincronizarAgora = useCallback(async (): Promise<ResultadoSync | undefined> => {
    const e = ref.current;
    if (!e || sessaoRecusada()) return undefined;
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
    const ciclo = criarCiclo({
      parado: sessaoRecusada,
      online: () => lerRede().online,
      aprender: () => aprender(e),
      processar: async () => {
        await filaCampo(e).processar(op.current.enviador ?? enviarHttp);
        await op.current.depois?.();
      },
      // o catálogo que falhou também volta na hora do recuo: sem isso, um 401 logo que o sinal volta (a renovação ainda esfriando) só
      // seria tentado de novo dali a 5 min
      proxima: async () => {
        const fila = await filaCampo(e).proximaTentativa();
        const catalogo = recuo.current.ate > Date.now() ? recuo.current.ate : null;
        // SEG-77: com o envio suspenso a volta é em segundos, mesmo com a fila vazia (pode haver assinatura esperando)
        const volta = envioSuspenso() ? Date.now() + ESPERA_SUSPENSAO_MS : null;
        const horas = [fila, catalogo, volta].filter((x): x is number => !!x);
        return horas.length ? Math.min(...horas) : null;
      },
      aCadaMs: A_CADA_MS,
    });
    const rodar = () => void ciclo.rodar();
    // o sinal voltou (ou mudou o dono): o recuo do catálogo recomeça do zero
    const voltou = () => {
      recuo.current = { falhas: 0, ate: 0 };
      rodar();
    };
    recuo.current = { falhas: 0, ate: 0 };
    // a hora do último catálogo aparece no topo mesmo antes da primeira rodada (e sem sinal)
    void metaCatalogo(e).ler().then((m) => vivo && m && marcarUltimaSync(m.baixado_em));
    rodar();
    const solta = aoVoltarOnline(voltou);
    // o sinal também volta sem o evento do navegador (Wi-Fi sem internet que se recupera: quem percebe é a sonda): sobe a fila do mesmo jeito
    const soltaRede = aoFicarOnline(voltou);
    // entrou item novo (um «Enviar ao sistema» que não passou): tenta já, se houver sinal
    const novo = aoEnfileirar(() => ciclo.novo());
    // SEG-77: a recusa pode chegar num envio feito na tela, fora do ciclo (a assinatura): a volta é marcada na hora
    let volta: ReturnType<typeof setTimeout> | undefined;
    const soltaSuspensao = aoMudarSuspensao(() => {
      clearTimeout(volta);
      if (envioSuspenso()) volta = setTimeout(rodar, ESPERA_SUSPENSAO_MS);
    });
    return () => {
      vivo = false;
      ciclo.parar();
      solta();
      soltaRede();
      novo();
      soltaSuspensao();
      clearTimeout(volta);
    };
  }, [chave]);

  return { sincronizarAgora };
}
