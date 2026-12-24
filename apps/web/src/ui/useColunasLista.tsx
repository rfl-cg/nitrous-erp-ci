// «Gerenciar colunas» de uma lista em `TabelaResponsiva`: guarda a escolha no navegador (`usePrefLocal`), devolve as colunas
// visíveis e o menu pronto (`ColunasMenu`). Colunas com `papel` (seleção e ações) ficam sempre; `desligada` = fora do padrão.
import { alternarNaLista } from "../lib/alternar-na-lista";
import { ehListaTexto, usePrefLocal } from "../lib/prefs-local";
import { ColunasMenu } from "./ColunasMenu";
import type { ColunaResponsiva } from "./ListaCartoes";

export type ColunaOpcional = ColunaResponsiva & { desligada?: boolean };

export function useColunasLista(chave: string, todas: ColunaOpcional[]) {
  const opcoes = todas.filter((c) => !c.papel);
  const padrao = opcoes.filter((c) => !c.desligada).map((c) => c.id);
  const [marcadas, setMarcadas] = usePrefLocal<string[]>(chave, padrao, ehListaTexto);
  const ver = (id: string) => marcadas.includes(id);
  return {
    ver,
    colunas: todas.filter((c) => c.papel || ver(c.id)),
    menu: (
      <ColunasMenu
        colunas={opcoes.map((c) => ({ id: c.id, rotulo: c.label }))}
        visiveis={marcadas}
        aoAlternar={(id, marcada) => setMarcadas(alternarNaLista(marcadas, id, marcada))}
        aoRestaurar={() => setMarcadas(padrao)}
        cabecalho="Colunas visíveis"
        rotulo="Gerenciar colunas"
        title="Gerenciar colunas"
        variante="icone"
        testId="gerenciar-colunas"
      />
    ),
  };
}
