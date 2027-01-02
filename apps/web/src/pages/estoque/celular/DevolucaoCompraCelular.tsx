// Devolução ao fornecedor no celular (CEL-10): mesma lógica de `DevolucaoCompra.tsx` em uma Folha com LinhaProduto.
import { Check } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { brl } from "../../../lib/format";
import { useFormatosGerais } from "../../../lib/gerais";
import { decimalEditavel, parseNum } from "../../../lib/numeros";
import { useCan } from "../../../lib/session";
import { Folha } from "../../../ui/celular/Folha";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { comUnidade, LinhaProduto } from "../../../ui/LinhaProduto";
import { Button, Field } from "../../../ui/ui";
import { passoNaFaixa } from "../../campo/quantidade-regras";
import { Stepper } from "../../campo/Stepper";
import { NotaDaDevolucao } from "../../fiscal/NotaDaDevolucao";
import type { EstadoDevolucaoCompra } from "../DevolucaoCompra";
import "../estoque.css";
import "./compras-celular.css";

export default function DevolucaoCompraCelular({ open, temNotaOrigem, d }: { open: boolean; temNotaOrigem: boolean; d: EstadoDevolucaoCompra }) {
  const fmt = useFormatosGerais();
  const can = useCan();
  const sujo = open && !d.feita && (Object.values(d.qtds).some((v) => v.trim() !== "") || d.obs.trim() !== "");
  const guarda = useFecharComPergunta(sujo, d.fechar);
  const alterar = (ordem: number, disponivel: string, delta: number) => d.setQtds({ ...d.qtds, [ordem]: passoNaFaixa(d.qtds[ordem] ?? "", disponivel, delta) });

  const rodape = d.feita ? (
    <Button type="button" className="cel-bt primary alto largo" onClick={d.fechar} data-testid="devolucao-compra-fechar">
      Fechar
    </Button>
  ) : (
    <div className="cmp-folha-rodape-resumo">
      <div className="cmp-folha-tot">
        <span>A devolver</span>
        <strong>{d.linhas.some((l) => !l.valor_unit) ? "—" : brl(d.estimado)}</strong>
      </div>
      {d.info.data?.pode_devolver && (
        <Button
          type="button"
          className="cel-bt primary alto"
          carregando={d.enviando}
          disabled={d.enviando || d.escolhidos.length === 0}
          onClick={() => void d.confirmar()}
          data-testid="confirmar-devolucao-compra"
        >
          <Check aria-hidden="true" />
          Confirmar devolução
        </Button>
      )}
    </div>
  );

  return (
    <>
    <Folha
      aberta={open}
      titulo={`Devolver ao fornecedor${d.info.data ? ` · compra nº\u00a0${d.info.data.numero}` : ""}`}
      onFechar={guarda.pedir}
      rodape={rodape}
    >
      <span ref={guarda.ref} hidden />
      {d.feita ? (
        <div className="cmp-form-bloco" data-testid="devolucao-compra-feita">
          <h3>
            <Check className="ic" aria-hidden="true" /> {`Devolução nº\u00a0${d.feita.codigo} registrada`}
          </h3>
          <p>
            <b className="num">{brl(d.feita.valor)}</b> · {d.feita.estoque_devolvido ? "baixado do estoque" : "sem saída de estoque"}
          </p>
          {parseNum(d.feita.abatido) > 0 && <p>Abatido das contas a pagar da compra: {brl(d.feita.abatido)}.</p>}
          {parseNum(d.feita.a_receber) > 0 && (
            <div className="cmp-grupo">
              <p>A compra já estava paga: o fornecedor deve {brl(d.feita.a_receber)}, lançado em contas a receber.</p>
              {can("financeiro.receber.ver") && (
                <Link className="btn" to="/financeiro/contas-a-receber" search={{ origem: "devolucao_compra", origem_id: d.feita.id } as never}>
                  Ver no financeiro
                </Link>
              )}
            </div>
          )}
          <p className="cmp-mudo">{d.feita.nota_devolucao}</p>
          <NotaDaDevolucao tipo="compra" id={d.feita.id} notaId={d.feita.nota_fiscal_id} podeGerar={temNotaOrigem} />
        </div>
      ) : estadoDaLista(d.info, false) === "erro" ? (
        <ErroCarregar q={d.info} oque="os itens da compra" />
      ) : d.info.isLoading || !d.info.data ? (
        <p className="cmp-mudo" role="status">Carregando…</p>
      ) : !d.info.data.pode_devolver ? (
        <p className="cmp-erro" role="alert">{d.info.data.motivo}</p>
      ) : (
        <div className="cmp-form-bloco">
          <p className="cmp-mudo">
            {d.info.data.fornecedor_nome} · já devolvido {brl(d.info.data.ja_devolvido)}. A quantidade é informada na unidade da compra.
          </p>
          <div className="cel-cartao">
            <ul className="lp-lista" aria-label="Produtos devolvidos">
              {d.linhas.map((l) => (
                /* Foto sem ação de toque: CEL-09A plugará o visualizador compartilhado na junção do lote */
                <LinhaProduto
                  key={l.ordem}
                  foto={l.foto_id}
                  nome={l.nome}
                  secundaria={l.codigo}
                  colunas={[
                    { titulo: "Comprado", valor: comUnidade(fmt.qtd(l.comprado), l.unidade) },
                    { titulo: "Devolvido", valor: comUnidade(fmt.qtd(l.devolvido), l.unidade) },
                    { titulo: "Preço", valor: fmt.valorUnit(l.valor_unit) },
                  ]}
                >
                  {parseNum(l.disponivel) > 0 ? (
                    <div className="cmp-dev-ctrl">
                      <Stepper
                        nome={l.nome}
                        valor={parseNum(d.qtds[l.ordem] ?? "") || 0}
                        max={parseNum(l.disponivel)}
                        onMenos={() => alterar(l.ordem, l.disponivel, -1)}
                        onMais={() => alterar(l.ordem, l.disponivel, 1)}
                        campo={{ rotulo: `Quantidade a devolver de ${l.nome}`, texto: d.qtds[l.ordem] ?? "", aoDigitar: (t) => d.setQtds({ ...d.qtds, [l.ordem]: t }) }}
                      />
                      <button
                        type="button"
                        className="btn ghost"
                        onClick={() => d.setQtds({ ...d.qtds, [l.ordem]: decimalEditavel(l.disponivel, 0) })}
                        aria-label={`Devolver tudo de ${l.nome}`}
                      >
                        Tudo
                      </button>
                    </div>
                  ) : (
                    <small className="cmp-mudo">Já devolvido</small>
                  )}
                </LinhaProduto>
              ))}
            </ul>
          </div>
          <Field label="Observação">
            <input value={d.obs} onChange={(e) => d.setObs(e.target.value)} maxLength={300} aria-label="Observação da devolução" />
          </Field>
          {d.erro && <p className="cmp-erro" role="alert">{d.erro}</p>}
          <p className="cmp-mudo">{d.info.data.nota_devolucao}</p>
        </div>
      )}
    </Folha>
    {guarda.node}
    </>
  );
}
