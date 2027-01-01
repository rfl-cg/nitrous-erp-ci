import { DownloadSimple } from "@phosphor-icons/react";
import type { FormatoExportacao } from "../lib/urlExportacao";

// DUP-240: os dois itens «Exportar Excel (.xlsx)» e «Exportar CSV» do menu «Mais» das listas de pessoas e de itens.
// A tela decide se a pessoa pode exportar (`can(...)`) e passa o `close` do `Popover`.
export function ItensExportar({ close, exportar, baixando }: { close: () => void; exportar: (formato: FormatoExportacao) => unknown; baixando: boolean }) {
  return (
    <>
      <button className="it" onClick={() => (close(), exportar("xlsx"))} aria-disabled={baixando || undefined}>
        <DownloadSimple className="ic" />
        Exportar Excel (.xlsx)
      </button>
      <button className="it" onClick={() => (close(), exportar("csv"))} aria-disabled={baixando || undefined}>
        <DownloadSimple className="ic" />
        Exportar CSV
      </button>
    </>
  );
}
