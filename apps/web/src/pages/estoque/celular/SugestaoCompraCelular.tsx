// Sugestão de compra (reposição) no celular (CEL-10): mesma lógica de `SugestaoCompra.tsx` em uma Folha com LinhaProduto.
import { Check } from "@phosphor-icons/react";
import { brl, contagem } from "../../../lib/format";
import { parseNum, qtd } from "../../../lib/numeros";
import { useCan } from "../../../lib/session";
import { Folha } from "../../../ui/celular/Folha";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { Secao } from "../../../ui/celular/Secao";
import { ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { comUnidade, juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { Button } from "../../../ui/ui";
import type { EstadoSugestaoCompra } from "../SugestaoCompra";
import "../../itens/preco-fornecedor.css";
import "../estoque.css";
import "./compras-celular.css";

export default function SugestaoCompraCelular({ open, s }: { open: boolean; s: EstadoSugestaoCompra }) {
  const can = useCan();
  const nFornecedores = new Set(s.escolhidos.map((x) => x.g.fornecedor_id)).size;
  const sujo = open && !s.geradas && (Object.keys(s.qtds).length > 0 || Object.values(s.fora).some(Boolean));
  const guarda = useFecharComPergunta(sujo, s.fechar);

  const rodape = s.geradas ? (
    <Button type="button" className="cel-bt primary alto largo" onClick={s.fechar} data-testid="sugestao-fechar">
      Fechar
    </Button>
  ) : (
    <>
      <Button type="button" className="cel-bt alto" onClick={guarda.pedir}>
        Cancelar
      </Button>
      {can("estoque.compras.criar") && (
        <Button
          type="button"
          className="cel-bt primary alto"
          carregando={s.enviando}
          disabled={s.enviando || s.escolhidos.length === 0}
          onClick={() => void s.gerar()}
          data-testid="gerar-compras-reposicao"
        >
          <Check aria-hidden="true" />
          Gerar compras ({nFornecedores})
        </Button>
      )}
    </>
  );

  return (
    <>
    <Folha aberta={open} titulo="Sugestão de compra" onFechar={guarda.pedir} rodape={rodape}>
      <span ref={guarda.ref} hidden />
      {s.geradas ? (
        <div className="cmp-form-bloco" data-testid="sugestao-gerada">
          <h3>
            <Check className="ic" aria-hidden="true" /> {contagem(s.geradas.length, "compra gerada", "compras geradas")} em rascunho
          </h3>
          <div className="cel-cartao">
            <ul className="cmp-parc-lista">
              {s.geradas.map((c) => (
                <li key={c.numero}>
                  <div className="cmp-parc-info">
                    <strong>{`Compra nº\u00a0${c.numero}`}</strong>
                    <small>{c.fornecedor_nome}</small>
                  </div>
                  <div className="cmp-parc-val">
                    <strong>{brl(c.total)}</strong>
                  </div>
                </li>
              ))}
            </ul>
          </div>
          <p className="cmp-mudo">Elas não lançam estoque nem financeiro: confira na lista, receba a mercadoria e confirme.</p>
        </div>
      ) : estadoDaLista(s.sug, false) === "erro" ? (
        <ErroCarregar q={s.sug} oque="a sugestão de compra" />
      ) : s.sug.isLoading || !s.sug.data ? (
        <p className="cmp-mudo" role="status">Carregando…</p>
      ) : s.grupos.length === 0 ? (
        <p data-testid="sugestao-vazia">Nenhuma reposição necessária: o estoque está acima do mínimo e da previsão (considerando o que está a receber).</p>
      ) : (
        <div className="cmp-form-bloco" data-testid="sugestao-lista">
          <p className="cmp-mudo">
            {s.sug.data.loja_nome}. Média de saída dos últimos {s.sug.data.dias_media} dias, vezes o prazo do fornecedor + {s.sug.data.dias_seguranca} de margem; já descontado o que está a receber. Quantidades em unidades de estoque.
          </p>
          {s.grupos.map((g) => (
            <Secao key={g.fornecedor_id ?? "sem"} titulo={g.fornecedor_nome || "Sem fornecedor"} resumo={brl(g.total)}>
              <div className="cel-cartao" data-testid="sugestao-grupo">
                {!g.fornecedor_id && (
                  <p className="cmp-mudo" style={{ padding: "12px 16px 0" }}>
                    Cadastre o fornecedor no produto (ou compre uma vez) para gerar a compra.
                  </p>
                )}
                <ul className="lp-lista" aria-label={g.fornecedor_nome || "Sem fornecedor"}>
                  {g.itens.map((i) => {
                    const qVal = s.qtds[i.item_id] ?? i.sugerida;
                    return (
                      /* Foto sem ação de toque: CEL-09A plugará o visualizador compartilhado na junção do lote */
                      <LinhaProduto
                        key={i.item_id}
                        foto={i.foto_id}
                        nome={i.nome}
                        secundaria={juntar(i.codigo, i.motivo === "abaixo_do_minimo" ? "Abaixo do mínimo" : "Pela previsão de saída")}
                        colunas={[
                          { titulo: "Saldo", valor: comUnidade(qtd(i.atual), i.unidade) },
                          { titulo: "Mínimo", valor: comUnidade(qtd(i.minimo), i.unidade) },
                          { titulo: "A receber", valor: comUnidade(qtd(i.a_chegar), i.unidade) },
                        ]}
                      >
                        {i.fornecedor_motivo && (
                          <small className="repos-motivo-forn" data-testid="repos-motivo-fornecedor" style={{ display: "block", marginTop: 4 }}>
                            {i.fornecedor_motivo}
                          </small>
                        )}
                        {g.fornecedor_id && (
                          <div className="cmp-dev-ctrl">
                            <label className="cmp-check" style={{ minHeight: 44 }}>
                              <input
                                type="checkbox"
                                checked={!s.fora[i.item_id]}
                                onChange={(e) => s.setFora({ ...s.fora, [i.item_id]: !e.target.checked })}
                                aria-label={`Incluir ${i.nome}`}
                              />
                              <span>Incluir</span>
                            </label>
                            <input
                              inputMode="decimal"
                              value={qVal}
                              onChange={(e) => s.setQtds({ ...s.qtds, [i.item_id]: e.target.value })}
                              aria-label={`Quantidade a comprar de ${i.nome}`}
                            />
                            {i.custo_unit !== "" && <small className="cmp-mudo">{brl(String(parseNum(qVal) * parseNum(i.custo_unit)))}</small>}
                          </div>
                        )}
                      </LinhaProduto>
                    );
                  })}
                </ul>
              </div>
            </Secao>
          ))}
          {s.erro && <p className="cmp-erro" role="alert">{s.erro}</p>}
        </div>
      )}
    </Folha>
    {guarda.node}
    </>
  );
}
