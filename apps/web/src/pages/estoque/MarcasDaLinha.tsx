// CT-10: «Mais opções» da linha da compra, para marcá-la como uso e consumo ou ativo imobilizado. Vem num pedaço à parte para não
// crescer o da tela de compras (teto do bundle).
import { gatilhoMais } from "../../ui/GatilhoMais";
import { Popover } from "../../ui/ui";

export function MarcasDaLinha({ nome, uso, ativo, aoMarcar }: { nome: string; uso?: boolean; ativo?: boolean; aoMarcar: (ativo: boolean) => void }) {
  return (
    <Popover align="left" titulo={nome} trigger={gatilhoMais({ soIcone: true, classe: "icon-btn linha-marcar", rotulo: `Mais opções de ${nome}`, testid: "linha-marcar" })}>
      {(close) => (
        <>
          {!uso && (
            <button type="button" className="it" onClick={() => (close(), aoMarcar(false))}>
              Marcar como uso e consumo
            </button>
          )}
          {!ativo && (
            <button type="button" className="it" onClick={() => (close(), aoMarcar(true))}>
              Marcar como ativo imobilizado
            </button>
          )}
        </>
      )}
    </Popover>
  );
}
