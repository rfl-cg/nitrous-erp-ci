// Seção recolhível do celular: um cartão cujo título abre e fecha o conteúdo, montado só na primeira abertura; fechada, o
// que foi escrito nela continua. A página da venda, a da compra, a da cotação e a conferência do XML usam esta (CEL-10).
import { CaretDown } from "@phosphor-icons/react";
import { useState, type ReactNode } from "react";
import "./celular.css";
import "./recolhivel.css";

export function Recolhivel({ titulo, classe, aberta = false, aoAlternar, sempreMontada = false, children }: {
  titulo: string;
  /** Classe da tela no cartão; o corpo recebe `<classe>-corpo`. */
  classe: string;
  /** Aberta ao montar; com `aoAlternar`, quem chama também pode abri-la depois (campo recusado dentro dela). */
  aberta?: boolean;
  aoAlternar?: (aberta: boolean) => void;
  /** Campos de formulário: ficam montados mesmo fechados, para o erro do servidor achar o campo assim que ela abre. */
  sempreMontada?: boolean;
  children: ReactNode;
}) {
  const [montada, setMontada] = useState(aberta || sempreMontada);
  return (
    <details
      className={`cel-cartao cel-recolhivel ${classe}`}
      open={aberta || undefined}
      onToggle={(e) => {
        const agora = e.currentTarget.open;
        if (agora) setMontada(true);
        aoAlternar?.(agora);
      }}
    >
      <summary>
        {titulo}
        <CaretDown aria-hidden="true" />
      </summary>
      {montada && <div className={`cel-recolhivel-corpo ${classe}-corpo`}>{children}</div>}
    </details>
  );
}
