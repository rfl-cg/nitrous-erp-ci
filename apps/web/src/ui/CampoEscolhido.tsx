// DUP-264: o que foi escolhido numa busca, num campo só de leitura com o botão que desfaz ao lado (`.inbtn`).
// Estava escrito igual no vale, nos filtros da lista de vendas, na venda e na compra.
// DUP-265: a lista de espera (`espera-cli`, botão solto) e o item alternativo (botão «Trocar») também usam; classe, texto do botão e `data-testid` são parâmetros.
// Para o nome em forma de chip (quem paga ou recebe, no Financeiro) existe o `EntidadeEscolhida`.
import { X } from "@phosphor-icons/react";
import { Input } from "./ui";

export function CampoEscolhido({ nome, campo, rotulo, onLimpar, className = "inbtn", textoBotao, testid }: {
  nome: string;
  /** Nome acessível do campo. */
  campo: string;
  /** Nome acessível do botão; sem ele (e com `textoBotao`), o nome do botão é o próprio texto. */
  rotulo?: string;
  /** Sem ele o botão não aparece (venda travada). */
  onLimpar?: () => void;
  /** Invólucro: `inbtn` (botão colado ao campo) ou a classe da tela que o quer separado. */
  className?: string;
  /** Texto no lugar do ícone «X» (ex.: «Trocar»). */
  textoBotao?: string;
  /** `data-testid` do campo. */
  testid?: string;
}) {
  return (
    <div className={className}>
      <Input value={nome} readOnly aria-label={campo} data-testid={testid} />
      {onLimpar && (
        <button className="btn" type="button" onClick={onLimpar} aria-label={rotulo}>
          {textoBotao ?? <X className="ic" />}
        </button>
      )}
    </div>
  );
}
