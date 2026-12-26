import { fmtDiaISO } from "../lib/datas";
import { ChipFiltro } from "./ChipFiltro";

/** Chip de filtro por texto: o campo abre no Popover; Enter (ou OK) aplica e o campo vazio tira o filtro. */
export function ChipTexto({ rotulo, valor, aoAplicar, dica, tipo = "text" }: { rotulo: string; valor: string; aoAplicar: (v: string) => void; dica?: string; tipo?: "text" | "date" }) {
  return (
    <ChipFiltro rotulo={rotulo} ativo={!!valor} texto={tipo === "date" ? fmtDiaISO(valor) : valor}>
      {(fechar) => (
        <form
          style={{ padding: 6, width: 240, display: "flex", gap: 6 }}
          onSubmit={(e) => {
            e.preventDefault();
            aoAplicar(String(new FormData(e.currentTarget).get("v") ?? "").trim());
            fechar();
          }}
        >
          <input name="v" type={tipo} defaultValue={valor} placeholder={dica ?? `Filtrar por ${rotulo.toLowerCase()}`} autoFocus aria-label={rotulo} />
          <button className="btn">OK</button>
        </form>
      )}
    </ChipFiltro>
  );
}
