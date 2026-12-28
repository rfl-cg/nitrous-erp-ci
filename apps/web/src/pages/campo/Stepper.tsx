import { Minus, Plus, Trash } from "@phosphor-icons/react";
import { useRef, useState, type CSSProperties } from "react";
import { flushSync } from "react-dom";
import { comUnidade, qtd, virgula } from "../../lib/numeros";
import { useCasasQtd } from "./casas-qtd";
import { limparQuantidade, quantidadeDigitada } from "./quantidade-regras";

/**
 * Quantidade − n + com alvos de 44 px. Zerar pelo «−» remove o item (quem chama decide).
 * VU-17: tocar no número abre o teclado numérico. Cada valor válido já vale (total e barra recalculam como no «+»); sair com o campo
 * vazio ou em zero volta à quantidade de antes, para um engano não apagar o item.
 */
export function Stepper({ nome, unidade, valor, onMenos, onMais, onDigitar, lixeira }: { /** Com 1 ou menos, o «−» mostra a lixeira: o toque tira o item (CEL-05). */ lixeira?: boolean; nome: string; /** Unidade escrita junto do número («1,5 kg»); «un» não aparece. */ unidade?: string | null; valor: number; onMenos: () => void; onMais: () => void; onDigitar: (n: number) => void }) {
  const casas = useCasasQtd();
  const [texto, setTexto] = useState<string | null>(null); // só enquanto digita
  const antes = useRef(valor);
  const campo = useRef<HTMLInputElement>(null);
  const botao = useRef<HTMLButtonElement>(null);
  const abrir = () => {
    antes.current = valor;
    // síncrono: o iPhone só abre o teclado se o foco acontecer dentro do próprio toque
    flushSync(() => setTexto(virgula(String(valor))));
    campo.current?.focus();
    campo.current?.select();
  };
  const fechar = () => {
    if (texto !== null && !quantidadeDigitada(texto, casas) && valor !== antes.current) onDigitar(antes.current);
    setTexto(null);
  };
  return (
    <span className="cp-stp" role="group" aria-label={`Quantidade de ${nome}`}>
      <button type="button" aria-label={`Menos ${nome}`} onClick={onMenos}>
        {lixeira && valor <= 1 ? <Trash className="ic" /> : <Minus className="ic" />}
      </button>
      {texto === null ? (
        <button ref={botao} type="button" className="cp-stp-n" aria-label={`Digitar quantidade: ${nome}, agora ${qtd(valor)}`} onClick={abrir} data-testid="campo-qtd">
          <b className="num" aria-live="polite">{comUnidade(qtd(valor), unidade)}</b>
        </button>
      ) : (
        <input
          ref={campo}
          className="cp-stp-n num"
          style={{ "--n": Math.max(2, texto.length) } as CSSProperties}
          inputMode={casas === 0 ? "numeric" : "decimal"}
          enterKeyHint="done"
          autoComplete="off"
          aria-label={`Digitar quantidade: ${nome}`}
          data-testid="campo-qtd-campo"
          value={texto}
          onChange={(e) => {
            const t = limparQuantidade(e.target.value, casas, texto);
            setTexto(t);
            const n = quantidadeDigitada(t, casas);
            if (n && n !== valor) onDigitar(n);
          }}
          onBlur={fechar}
          onKeyDown={(e) => {
            if (e.key !== "Enter") return;
            e.preventDefault();
            campo.current?.blur();
            requestAnimationFrame(() => botao.current?.focus());
          }}
        />
      )}
      <button type="button" aria-label={`Mais ${nome}`} onClick={onMais}>
        <Plus className="ic" />
      </button>
    </span>
  );
}
