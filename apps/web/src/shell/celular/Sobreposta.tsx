// CEL-01: uma tela que abre por cima (Menu, módulo, conta, leitor). Entra na mesma pilha de camadas das folhas: o «voltar» do
// aparelho e o Esc fecham a de cima, e o foco fica nela. Sem animação: é troca de aba, coisa de uso o dia inteiro.
import { useRef, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { useLayer } from "../../ui/layers";
import "../../ui/celular/celular.css";

export function Sobreposta({ nome, testid, topo, rodape, onFechar, coberta, children }: { nome: string; testid: string; topo: ReactNode; rodape?: ReactNode; onFechar: () => void; /** Há outra camada por cima desta. */ coberta?: boolean; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  useLayer(true, ref, onFechar, true, true);
  return createPortal(
    <div ref={ref} className="cs-sobre" role="dialog" aria-modal="true" aria-label={nome} tabIndex={-1} data-testid={testid} inert={coberta} aria-hidden={coberta || undefined}>
      {/* as classes do molde `Tela`, sem a memória de rolagem dele: aqui quem rola é a própria camada, não a página */}
      <div className="cel cel-tela">
        {topo}
        <div className="cel-corpo">{children}</div>
        {rodape}
      </div>
    </div>,
    document.body,
  );
}
