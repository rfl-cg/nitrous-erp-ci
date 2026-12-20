// DUP-215: o botão «Mais ações» (ou «Mais» / «Ações») que abre um `Popover` nas listas. Cada tela escrevia o seu, 17 vezes, com
// o mesmo `<button ref className="btn ghost" onClick={toggle} aria-expanded={open}>` + ícone `DotsThree` + texto. Aqui está o único:
// o `trigger` do `Popover` recebe a função que `gatilhoMais(...)` devolve, e o HTML é o de antes (classes, `aria-expanded`, ordem).
//
//   <Popover align="right" trigger={gatilhoMais({ rotulo: "Mais ações", contagem: sel.length })}>…</Popover>
//
// Fica de fora (outro desenho, não este botão): o botão de ícone por linha (`icon-btn`, com `aria-label` próprio), o «Editar ▾» e o
// «Compartilhar ▾» (texto antes do ícone) e os de período/exportar.
import { DotsThree } from "@phosphor-icons/react";
import type { ComponentProps, ReactNode } from "react";
import type { Popover } from "./ui";

type GatilhoDoPopover = ComponentProps<typeof Popover>["trigger"];

export type OpcoesGatilhoMais = {
  /** Texto do botão. Padrão: «Mais ações» (as listas de Cadastros, Itens e Estoque usam «Mais»; o lote usa «Ações»). */
  rotulo?: string;
  /** Itens marcados: com `contagem > 0` o texto ganha « (N)». */
  contagem?: number;
  /** `data-testid` do botão (`mais-acoes-boletos`, `lote-acoes`). */
  testid?: string;
  /** Classe do botão. Padrão: `btn ghost` (o botão do lote usa `btn`). */
  classe?: string;
  /** Só o ícone, sem texto: o `rotulo` vira o `aria-label` (único caso em que ele existe). */
  soIcone?: boolean;
};

/** O `trigger` do `Popover` para o botão «Mais ações»: `<Popover trigger={gatilhoMais({ … })}>`. */
export function gatilhoMais({ rotulo = "Mais ações", contagem, testid, classe = "btn ghost", soIcone }: OpcoesGatilhoMais = {}): GatilhoDoPopover {
  return function Gatilho({ toggle, ref, open }): ReactNode {
    return (
      <button ref={ref} className={classe} onClick={toggle} aria-expanded={open} aria-label={soIcone ? rotulo : undefined} data-testid={testid}>
        <DotsThree className="ic" />
        {soIcone ? null : contagem !== undefined && contagem > 0 ? `${rotulo} (${contagem})` : rotulo}
      </button>
    );
  };
}
