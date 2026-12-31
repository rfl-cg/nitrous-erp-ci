// O índice lateral da ListaAZ: a lista vai junto com o dedo, sem animação, e a letra apontada aparece grande ao lado.
// Para o teclado e o leitor de tela é uma lista de opções de uma parada só: setas, Home, End ou a própria letra saltam;
// Enter leva o foco para a seção.
import { useEffect, useId, useRef, useState, type KeyboardEvent, type PointerEvent } from "react";
import { vibrar } from "../../lib/midia";
import { semAcento } from "../../lib/texto";
import "./az.css";

export type IndiceLetrasProps = {
  /** Só as letras com alguém. */
  letras: readonly string[];
  /** A letra que está no alto da lista. */
  atual: string;
  aoEscolher: (letra: string) => void;
  /** Enter: quem usa o teclado vai para os nomes da letra. */
  aoConfirmar?: (letra: string) => void;
  /** Para a lista posicionar o índice entre o topo e a barra de baixo. */
  refIndice?: (el: HTMLUListElement | null) => void;
};

const nomeDa = (letra: string) => (letra === "#" ? "Outros" : `Letra ${letra}`);

export function IndiceLetras({ letras, atual, aoEscolher, aoConfirmar, refIndice }: IndiceLetrasProps) {
  const id = useId();
  const [apontada, setApontada] = useState<{ letra: string; y: number } | null>(null);
  const [marcada, setMarcada] = useState(""); // fica acesa um instante depois de o dedo sair
  const dedo = useRef<number | null>(null); // o dedo que começou o gesto: os outros não contam
  const escolhida = useRef(""); // a última do gesto em curso: repetir o mesmo ponto não salta de novo
  const apagar = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(apagar.current), []);

  const ir = (e: PointerEvent<HTMLUListElement>) => {
    const opcoes = e.currentTarget.children;
    if (!opcoes.length) return;
    const primeira = opcoes[0].getBoundingClientRect();
    const i = Math.max(0, Math.min(opcoes.length - 1, Math.floor((e.clientY - primeira.top) / primeira.height)));
    const caixa = opcoes[i].getBoundingClientRect();
    const letra = letras[i];
    setApontada({ letra, y: Math.max(primeira.top, caixa.top + caixa.height / 2) });
    if (letra === escolhida.current) return;
    escolhida.current = letra;
    setMarcada(letra);
    vibrar("toque");
    aoEscolher(letra);
  };
  const soltar = (e: PointerEvent) => {
    if (e.pointerId !== dedo.current) return;
    dedo.current = null;
    setApontada(null);
    apagar.current = window.setTimeout(() => setMarcada(""), 500); // debounce:ok realce some depois do gesto, não é digitação
  };
  const tecla = (e: KeyboardEvent) => {
    const i = Math.max(0, letras.indexOf(atual));
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      return aoConfirmar?.(letras[i]);
    }
    const digitada = e.key.length === 1 ? semAcento(e.key).toUpperCase() : "";
    const alvo =
      e.key === "ArrowDown" ? letras[Math.min(letras.length - 1, i + 1)]
      : e.key === "ArrowUp" ? letras[Math.max(0, i - 1)]
      : e.key === "Home" ? letras[0]
      : e.key === "End" ? letras[letras.length - 1]
      : letras.find((l) => l === digitada);
    if (alvo === undefined) return;
    e.preventDefault();
    aoEscolher(alvo);
  };
  return (
    <>
      <ul
        ref={refIndice}
        className="cel-az-indice"
        role="listbox"
        aria-label="Índice alfabético"
        tabIndex={0}
        aria-activedescendant={atual ? `${id}-${atual}` : undefined}
        onKeyDown={tecla}
        onPointerDown={(e) => {
          e.preventDefault();
          // o segundo dedo também é capturado, para o clique dele não chegar à letra em que pousou
          e.currentTarget.setPointerCapture(e.pointerId);
          if (dedo.current !== null) return;
          dedo.current = e.pointerId;
          window.clearTimeout(apagar.current);
          escolhida.current = "";
          ir(e);
        }}
        onPointerMove={(e) => e.pointerId === dedo.current && ir(e)}
        onPointerUp={soltar}
        onPointerCancel={soltar}
        onLostPointerCapture={soltar}
      >
        {letras.map((letra) => (
          // o toque é da lista inteira (arrasto); o clique na opção é o do leitor de tela
          <li key={letra} id={`${id}-${letra}`} role="option" aria-selected={letra === atual} aria-label={nomeDa(letra)} className={letra === marcada ? "apontada" : undefined} onClick={() => aoEscolher(letra)}>
            {letra}
          </li>
        ))}
      </ul>
      {apontada && (
        <div className="cel-az-bola" aria-hidden="true" style={{ top: apontada.y }}>
          {apontada.letra}
        </div>
      )}
    </>
  );
}
