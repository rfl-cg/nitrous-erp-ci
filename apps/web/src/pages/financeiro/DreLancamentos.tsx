// LX-14a: os lançamentos por trás de um valor da DRE. Os filtros são os da própria DRE; a soma da lista é a da célula.
import type { Schemas } from "@nitrous/api-client";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { api, useCan } from "../../lib/session";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { TabelaResponsiva, type ColunaResponsiva } from "../../ui/ListaCartoes";
import { RodapePaginacao } from "../../ui/Paginacao";
import { Empty, Modal } from "../../ui/ui";
import { dataBRd, mv, ROTA } from "./comum";

/** Os filtros da DRE, os mesmos que a tela manda para montar a tabela. */
export type FiltrosDRE = {
  loja_id?: string;
  buscar_por: "movimentacao" | "competencia";
  de: string;
  ate: string;
  situacao: "" | "em_aberto" | "em_atraso" | "pago";
  centro_custo_id?: string;
  categoria_id?: string;
  exibir_transferencias: boolean;
};

/** A célula escolhida: os parâmetros da linha e da coluna, e o título. */
export type CelulaDRE = { titulo: string; alvo: { linha?: string; proprias?: boolean; fora?: boolean; mes?: string } };

/** O que se escreve sob a descrição; o valor principal não leva nada. */
const COMPONENTE: Record<string, string> = { juros: "Juros/multa", desconto: "Desconto", tarifa: "Tarifa" };

const COLUNAS: ColunaResponsiva[] = [
  { id: "data", label: "Data", prioridade: 1 },
  { id: "descricao", label: "Descrição", prioridade: 1 },
  { id: "entidade", label: "Cliente/fornecedor", prioridade: 2 },
  { id: "plano", label: "Plano de contas", prioridade: 3 },
  { id: "valor", label: "Valor", prioridade: 1 },
];

export function DreLancamentos({ celula, filtros, onClose }: { celula: CelulaDRE; filtros: FiltrosDRE; onClose: () => void }) {
  const can = useCan();
  const tamanho = useRegistrosPorPagina();
  const [page, setPage] = useState(1);
  const lista = useQuery({
    queryKey: ["fin-dre", "lancamentos", filtros, celula.alvo, page, tamanho],
    queryFn: () => api.call(api.client.GET("/financeiro/dre/lancamentos", { params: { query: { ...filtros, ...celula.alvo, page, per_page: tamanho } } })),
    placeholderData: keepPreviousData,
  });
  const itens = lista.data?.items ?? [];
  return (
    <Modal open wide onClose={onClose} title={celula.titulo}>
      <CorpoDaLista q={lista} oque="os lançamentos" vazio={itens.length === 0 ? <Empty title="Nenhum lançamento neste valor" /> : null}>
        <TabelaResponsiva rotulo="Lançamentos do valor" className="table-wrap" reiniciar={String(page)} paginada colunas={COLUNAS}>
          <table data-testid="dre-lancamentos">
            <thead>
              <tr>
                <th>Data</th>
                <th>Descrição</th>
                <th>Cliente/fornecedor</th>
                <th>Plano de contas</th>
                <th className="r">Valor</th>
              </tr>
            </thead>
            <tbody>
              {itens.map((p, i) => (
                <tr key={`${p.lancamento_id ?? ""}${p.componente}${p.conta_plano}${i}`} data-testid="linha-dre-lancamento">
                  <td className="num">{dataBRd(p.data)}</td>
                  <td>
                    {p.lancamento_id && can(`financeiro.${p.tipo}.ver`) ? (
                      <Link to={`${ROTA[p.tipo as keyof typeof ROTA]}/$id` as "/financeiro/contas-a-pagar/$id"} params={{ id: p.lancamento_id }}>
                        {p.numero} · {p.descricao}
                      </Link>
                    ) : (
                      <>
                        {p.numero > 0 ? `${p.numero} · ` : ""}
                        {p.descricao}
                      </>
                    )}
                    {(COMPONENTE[p.componente] || p.origem === "cartao") && <small className="muted" style={{ display: "block" }}>{p.origem === "cartao" ? "Cartão da empresa" : COMPONENTE[p.componente]}</small>}
                  </td>
                  <td>{p.entidade_nome || <span className="muted">—</span>}</td>
                  <td>{p.conta_plano || <span className="muted">—</span>}</td>
                  <td className={`r num ${Number(p.valor) < 0 ? "fin-neg" : ""}`}>{mv(p.valor)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
        <RodapePaginacao pagina={page} total={lista.data?.total ?? 0} tamanho={tamanho} paginar={setPage} nome="lançamentos" extra={<b className="num" data-testid="dre-lancamentos-soma">{mv(lista.data?.soma ?? "0.00")}</b>} botaoClasse="btn ghost" numero esconder="botoes" />
      </CorpoDaLista>
    </Modal>
  );
}
