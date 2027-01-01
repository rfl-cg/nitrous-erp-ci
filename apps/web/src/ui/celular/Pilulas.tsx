// Pílulas do celular (CEL-02): escolher uma opção, várias, ou filtrar rápido, com a contagem de cada uma quando houver.
// São botões de alternar (`aria-pressed`) num grupo com nome; a escolhida muda de cor e de peso da letra.
// O chip que abre um menu («Rótulo: valor») é outro: `ui/ChipFiltro`.
import "./celular.css";
import "./pilulas.css";

export type Pilula<V extends string> = { valor: V; rotulo: string; quantidade?: number; testid?: string };

export type PilulasProps<V extends string> = {
  /** O nome do grupo («Forma de pagamento», «Situação»). */
  rotulo: string;
  opcoes: readonly Pilula<V>[];
} & (
  | {
      multipla?: false;
      valor: V | null;
      /** Também é chamada ao tocar na que já está escolhida: filtro que se desliga é `v === valor ? null : v`. */
      aoEscolher: (valor: V) => void;
    }
  | { multipla: true; valor: readonly V[]; aoEscolher: (valores: V[]) => void }
);

export function Pilulas<V extends string>(props: PilulasProps<V>) {
  const escolhida = (v: V) => (props.multipla ? props.valor.includes(v) : props.valor === v);
  const tocar = (v: V) => {
    if (!props.multipla) return props.aoEscolher(v);
    props.aoEscolher(escolhida(v) ? props.valor.filter((x) => x !== v) : [...props.valor, v]);
  };
  return (
    <div className="cp-chips" role="group" aria-label={props.rotulo}>
      {props.opcoes.map((o) => (
        <button key={o.valor} type="button" className={`cp-chip ${escolhida(o.valor) ? "on" : ""}`} aria-pressed={escolhida(o.valor)} data-testid={o.testid} onClick={() => tocar(o.valor)}>
          {o.rotulo}
          {o.quantidade !== undefined && <span className="cp-chip-n">{o.quantidade}</span>}
        </button>
      ))}
    </div>
  );
}
