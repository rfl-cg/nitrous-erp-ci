// REG-05: os estados da lista que as duas vistas mostram do mesmo jeito.
import { ClockCounterClockwise } from "@phosphor-icons/react";
import { Empty } from "../../ui/ui";
import { filtrosAlterados, type Registros } from "./dados";

/** Fonte que não respondeu: a lista pode estar incompleta, e o total é só um mínimo. */
export function AvisoDeFalhas({ r }: { r: Registros }) {
  if (!r.falhas.length) return null;
  return (
    <div className="reg-alerta" role="alert">
      <span>Não foi possível consultar: {r.falhas.join(", ")}. A lista pode estar incompleta.</span>
      <button type="button" className="btn reg-alvo" onClick={() => void r.lista.refetch()}>Tentar novamente</button>
    </div>
  );
}

export function SemRegistros({ r }: { r: Registros }) {
  const titulo = r.pagina > 1 ? "Nenhum registro nesta página" : r.falhas.length ? "Não foi possível conferir todas as fontes" : "Nenhum registro no período";
  return (
    <Empty
      icon={<ClockCounterClockwise size={28} />}
      title={titulo}
      action={
        r.pagina > 1 ? (
          <button type="button" className="btn reg-alvo" onClick={() => r.irPagina(1)}>Voltar à primeira página</button>
        ) : filtrosAlterados(r.filtros) ? (
          <button type="button" className="btn reg-alvo" onClick={r.limpar}>Limpar filtros</button>
        ) : undefined
      }
    />
  );
}
