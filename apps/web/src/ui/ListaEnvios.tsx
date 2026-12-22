import { dataHoraBR } from "../lib/format";
import { Empty } from "./ui";

export type ItemEnvio = { id: string; texto: string; meta: string; criado_em: string; falhou?: boolean };

/** Histórico de envios (e-mail, link) de um registro: a aba «Envios» da nota fiscal e do lançamento usam a mesma lista. */
export function ListaEnvios({ itens, vazioTitulo, vazioTexto, classe = "timeline-v" }: { itens: ItemEnvio[]; vazioTitulo: string; vazioTexto: string; classe?: "timeline-v" | "fin-timeline" }) {
  if (itens.length === 0) return <Empty title={vazioTitulo} text={vazioTexto} />;
  return (
    <ul className={classe} data-testid="lista-envios">
      {itens.map((e) => (
        <li key={e.id} className={e.falhou ? "mau" : ""} data-status={e.falhou ? "falhou" : "enviado"}>
          {e.texto}
          <small>
            {dataHoraBR(e.criado_em)} · {e.meta}
          </small>
        </li>
      ))}
    </ul>
  );
}
