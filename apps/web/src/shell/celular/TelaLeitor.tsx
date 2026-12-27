// CEL-01: «Ler código» da barra (estoque e entregas): a câmera ou o código digitado levam ao produto.
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { brl } from "../../lib/format";
import { msgErroSimples } from "../../lib/erro";
import { comUnidade, qtd } from "../../lib/numeros";
import { api } from "../../lib/session";
import { Leitor } from "../../ui/celular/Leitor";
import { LinhaProduto } from "../../ui/LinhaProduto";
import { Spinner } from "../../ui/ui";
import type { Ir } from "./TelaMenu";

export default function LeituraDeCodigo({ ir }: { ir: Ir }) {
  const [codigo, setCodigo] = useState("");
  const busca = useQuery({
    queryKey: ["celular", "leitor", codigo],
    enabled: !!codigo,
    staleTime: 0,
    queryFn: () => api.call(api.client.GET("/produtos", { params: { query: { q: codigo, per_page: 10 } } })),
  });
  const achados = busca.data?.items ?? [];
  const resultado = !codigo ? null : busca.isFetching ? (
    <Spinner />
  ) : busca.isError ? (
    msgErroSimples(busca.error, "Não foi possível consultar o código.")
  ) : achados.length === 0 ? (
    `Nenhum produto com o código ${codigo}.`
  ) : (
    `${achados.length} ${achados.length === 1 ? "produto encontrado" : "produtos encontrados"} com o código ${codigo}.`
  );
  return (
    <>
      <Leitor aoLer={(v) => setCodigo(v.trim())} resultado={resultado} />
      {!busca.isFetching && achados.length > 0 && (
        <ul className="cel-cartao cs-achados">
          {achados.map((p) => (
            <LinhaProduto
              key={p.id}
              foto={p.foto_id}
              nome={
                <button type="button" className="cs-achado" onClick={() => ir(`/itens/produtos/${p.id}`)}>
                  {p.nome}
                </button>
              }
              colunas={[
                { titulo: "Código", valor: p.codigo },
                { titulo: "Estoque", valor: comUnidade(qtd(p.estoque), p.unidade_sigla) },
                { titulo: "Preço", valor: brl(p.valor_venda) },
              ]}
            />
          ))}
        </ul>
      )}
    </>
  );
}
