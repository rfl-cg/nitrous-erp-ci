// Fala → texto da busca (sugestoes-63): os estados do microfone, sem React e sem navegador. O reconhecedor é o de `lib/voz.ts`
// (nos testes, um falso). Só o texto final entra no campo.
import type { CallbacksReconhecedor, Reconhecedor } from "./voz.ts";

export type EstadoDitado = "parado" | "ouvindo" | "enviando";
export type MotivoDitado = Parameters<CallbacksReconhecedor["aoErro"]>[0];

export const AVISOS_DITADO: Record<MotivoDitado, string> = {
  permissao: "Microfone sem permissão. Libere o acesso nas configurações do navegador.",
  "sem-fala": "Nenhuma fala reconhecida. Toque no microfone e tente novamente.",
  rede: "Sem conexão. A busca por voz volta após a reconexão.",
  outro: "Não foi possível ouvir. Tente novamente ou digite a busca.",
};

/** O reconhecimento pontua a fala («Farinha de trigo.»): a pontuação do fim atrapalha a busca. */
export const limparFala = (texto: string) => texto.trim().replace(/[\s.!?…,;:]+$/u, "");

export function criarDitado({ reconhecedor, aoEstado, aoTexto, aoFalhar }: {
  reconhecedor: () => Reconhecedor | null;
  aoEstado: (estado: EstadoDitado) => void;
  aoTexto: (texto: string) => void;
  /** `erro`: o que o servidor respondeu, quando a transcrição é dele (limite de uso, permissão). */
  aoFalhar: (motivo: MotivoDitado, erro?: unknown) => void;
}) {
  // cada escuta tem a sua vez: o que chegar de uma escuta abandonada é ignorado
  let vez = 0;
  let atual: Reconhecedor | null = null;
  const cancelar = () => {
    vez++;
    atual?.cancelar();
    atual = null;
  };
  return {
    iniciar() {
      cancelar();
      const r = reconhecedor();
      if (!r) return aoFalhar("outro");
      const minha = vez;
      let respondeu = false;
      const viva = () => minha === vez;
      const cb: CallbacksReconhecedor = {
        aoFinal: (bruto) => {
          const texto = limparFala(bruto);
          if (!viva() || !texto) return;
          respondeu = true;
          aoTexto(texto);
        },
        aoErro: (motivo, erro) => {
          if (!viva() || respondeu) return;
          respondeu = true;
          aoFalhar(motivo, erro);
        },
        aoFim: () => {
          if (!viva()) return;
          vez++;
          atual = null;
          aoEstado("parado");
          if (!respondeu) aoFalhar("sem-fala");
        },
      };
      const falhou = () => { cb.aoErro("outro"); cb.aoFim(); };
      atual = r;
      aoEstado("ouvindo");
      try {
        r.iniciar(cb)?.catch(falhou);
      } catch {
        falhou();
      }
    },
    /** Encerra a fala: o do servidor envia o áudio agora. */
    parar() {
      if (!atual) return;
      if (atual.tipo === "servidor") aoEstado("enviando");
      atual.parar();
    },
    cancelar() {
      cancelar();
      aoEstado("parado");
    },
  };
}
