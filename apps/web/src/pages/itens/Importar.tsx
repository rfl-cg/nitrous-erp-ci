import { ImportarGenerico } from "../cadastros/Importar";
import { brl } from "../../lib/format";
import { TIPOS, type TipoItemRota } from "./comum";

export function ImportarItens({ rota }: { rota: TipoItemRota }) {
  const cfg = TIPOS[rota];
  return (
    <ImportarGenerico
      cfg={{
        base: `/${rota}`,
        rotaImportacao: "/importacoes-itens",
        voltar: `/itens/${rota}`,
        titulo: cfg.titulo,
        nome: cfg.nome,
        plural: cfg.plural,
        sub: rota === "produtos" ? "Nome, códigos, grupo, unidade, custo, preço, estoque e dados fiscais." : "Nome, código, custo, valor de venda e descrição.",
        colunas: [
          { label: "Código", render: (l) => <span className="mono muted">{(l.codigo as string) || "gerado"}</span> },
          ...(rota === "produtos" ? [{ label: "Grupo", render: (l: Record<string, unknown>) => <span className="muted">{(l.grupo as string) || "—"}</span> }] : []),
          { label: "Valor", render: (l) => <span className="num">{l.valor ? brl(l.valor as string) : "—"}</span> },
        ],
        chaves: [[rota], ["total"], ["grupos-produtos"]],
      }}
    />
  );
}
