// Folha «Ordenar» das listas em cartões: no celular não há cabeçalho de coluna para tocar.
import { Folha } from "../../../ui/celular/Folha";

export function FolhaOrdenar({ aberta, titulo, onFechar, opcoes, atual, detalhe, aoEscolher }: {
  aberta: boolean;
  titulo: string;
  onFechar: () => void;
  opcoes: readonly { id: string; label: string }[];
  /** Coluna que ordena a lista agora; `detalhe` diz o sentido dela. */
  atual: string;
  detalhe: string;
  aoEscolher: (id: string) => void;
}) {
  return (
    <Folha aberta={aberta} titulo={titulo} onFechar={onFechar}>
      <ul className="cel-acoes">
        {opcoes.map((c) => (
          <li key={c.id}>
            <button type="button" onClick={() => { aoEscolher(c.id); onFechar(); }}>
              <span>
                {c.label}
                {atual === c.id && <small>{detalhe}</small>}
              </span>
            </button>
          </li>
        ))}
      </ul>
    </Folha>
  );
}
