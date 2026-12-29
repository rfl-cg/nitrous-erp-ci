// Seção recolhível sob demanda para o celular do Financeiro: só monta (e consulta) o conteúdo quando a pessoa abre;
// fechada, mantém o que foi digitado. Controlável via `aberta` quando um erro do servidor precisa abrir a seção.
import { CaretDown } from "@phosphor-icons/react";
import { useEffect, useState, type ReactNode } from "react";

type Props = {
  titulo: string;
  subtitulo?: string;
  aberta?: boolean;
  aoAlternar?: (aberta: boolean) => void;
  children: ReactNode;
  testid?: string;
};

export function Recolhivel({ titulo, subtitulo, aberta: inicial = false, aoAlternar, children, testid }: Props) {
  const [aberta, setAberta] = useState(inicial);
  const [montada, setMontada] = useState(inicial);

  useEffect(() => {
    if (inicial) {
      setAberta(true);
      setMontada(true);
    }
  }, [inicial]);

  return (
    <details
      className="cel-cartao fin-recolhivel"
      open={aberta}
      data-testid={testid}
      onToggle={(e) => {
        const agora = e.currentTarget.open;
        setAberta(agora);
        if (agora) setMontada(true);
        aoAlternar?.(agora);
      }}
    >
      <summary>
        <span>
          {titulo}
          {subtitulo && <small className="fin-cel-mudo" style={{ display: "block", fontWeight: 400 }}>{subtitulo}</small>}
        </span>
        <CaretDown aria-hidden="true" />
      </summary>
      {montada && <div className="fin-recolhivel-corpo">{children}</div>}
    </details>
  );
}
