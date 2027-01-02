// Página da cotação no celular (CEL-10, desenho `cotacao.webp`): comparativo por item legível em 360 px com seleção
// do vencedor (melhor preço por item ou um fornecedor), resumo por fornecedor (frete, prazo, total, link, gerar compra),
// links públicos, observações e anexos. Consome `useCotacaoVer`, sem copiar lógica.
import { Circle, Copy, DotsThreeVertical, EnvelopeSimple, PencilSimple, RadioButton, ShoppingCart } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useLayoutEffect, useState } from "react";
import { brl, compraSituacaoClass, compraSituacaoLabel, contagem, dataHoraBR } from "../../../lib/format";
import { linkWeb } from "../../../lib/links";
import { parseNum, qtd } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { useCan } from "../../../lib/session";
import { lerSuporte } from "../../../lib/suporte";
import { Anexos } from "../../../ui/Anexos";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { EsqueletoLista, SemConexao } from "../../../ui/celular/Estados";
import { FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, type AcaoTopo } from "../../../ui/celular/Topo";
import { ErroCarregar, erroDoDetalhe } from "../../../ui/ErroCarregar";
import { comUnidade, LinhaProduto } from "../../../ui/LinhaProduto";
import { LinkPublico } from "../../../ui/LinkPublico";
import { Button, Empty } from "../../../ui/ui";
import { dataBRd } from "../comum";
import { SIT, useCotacaoVer } from "../cotacoesRegras";
import "../estoque.css";
import "./compras-celular.css";

export default function CotacaoVerCelular({ id }: { id: string }) {
  const can = useCan();
  const nav = useNavigate();
  const v = useCotacaoVer(id);
  const [folha, setFolha] = useState(false);
  // "melhor" = melhor preço por item (padrão quando > 1 resposta, igual ao desenho `cotacao.webp`); ou fornecedor_id
  const [escolha, setEscolha] = useState<string>("melhor");

  useLayoutEffect(() => {
    window.scrollTo(0, 0);
  }, [id]);

  const voltar = () => void nav({ to: "/estoque/cotacoes" });
  const c = v.c;
  const semRede = !c && (v.q.isPaused || (v.q.isError && ehErroDeRede(v.q.error)));

  if (!c || erroDoDetalhe(v.q)) {
    return (
      <div className="cmp-cel">
        <Tela nome={`cotacao:${id}`} topo={<Topo titulo="Cotação" aoVoltar={voltar} />}>
          {semRede ? (
            <>
              <SemConexao detalhe="Os dados da cotação aparecem quando a conexão voltar." />
              <Button type="button" className="cel-bt alto" onClick={() => void v.q.refetch()}>
                Tentar novamente
              </Button>
            </>
          ) : v.q.isLoading ? (
            <EsqueletoLista />
          ) : erroDoDetalhe(v.q) ? (
            <ErroCarregar q={v.q} oque="a cotação" />
          ) : (
            <Empty title="Cotação não encontrada" action={<button type="button" className="btn" onClick={voltar}>Voltar</button>} />
          )}
        </Tela>
      </div>
    );
  }

  const gerada = c.situacao === "compra_gerada";
  const respondidos = c.fornecedores.filter((f) => Boolean(f.respondido_em));
  const modoAtual = escolha === "melhor" && respondidos.length > 1
    ? "melhor_preco"
    : respondidos.some((f) => f.fornecedor_id === escolha)
      ? "fornecedor"
      : respondidos.length === 1
        ? "fornecedor"
        : "melhor_preco";
  const fornEscolhido = modoAtual === "fornecedor"
    ? (respondidos.find((f) => f.fornecedor_id === escolha) ?? respondidos[0])
    : undefined;

  const fornecedorDoItem = (itemId: string, melhorId?: string | null) => {
    if (modoAtual === "fornecedor" && fornEscolhido) {
      return fornEscolhido.valores?.[itemId] ? fornEscolhido : undefined;
    }
    if (!melhorId) return undefined;
    return c.fornecedores.find((f) => f.fornecedor_id === melhorId);
  };

  const totalSelecionado = (() => {
    if (v.custoOculto) return 0;
    if (modoAtual === "fornecedor" && fornEscolhido) return parseNum(fornEscolhido.total);
    return c.itens.reduce((s, it) => {
      const f = fornecedorDoItem(it.id, it.melhor_fornecedor_id);
      const val = f?.valores?.[it.id];
      return s + (val ? parseNum(val) * parseNum(it.quantidade) : 0);
    }, 0);
  })();

  const fornecedoresNoMelhor = new Set(c.itens.map((it) => it.melhor_fornecedor_id).filter(Boolean)).size;
  const podeEditar = !gerada && can("estoque.cotacoes.editar");
  const podeGerar = !gerada && respondidos.length > 0 && can("estoque.compras.criar");

  // O reenvio manda e-mail de verdade e o botão aparece onde o dedo acabou de tocar em «Salvar e enviar»: pergunta antes,
  // com o confirmar protegido contra o segundo toque.
  const enviar = async () => {
    if (c.enviada_em && !(await v.confirm("Reenviar a cotação aos fornecedores?", "Cada fornecedor receberá um novo e-mail.", "Reenviar cotação", false, "Cancelar", true))) return;
    await v.enviar();
  };

  const mais: AcaoDaFolha[] = [
    ...(!v.custoOculto ? [{ rotulo: "Copiar links", icone: Copy, aoTocar: () => void v.copiar() }] : []),
    ...(podeEditar ? [{ rotulo: c.enviada_em ? "Reenviar aos fornecedores" : "Enviar aos fornecedores", icone: EnvelopeSimple, aoTocar: () => void enviar() }] : []),
  ];

  const acoesTopo: [AcaoTopo?, AcaoTopo?] = [
    podeEditar ? { rotulo: "Editar cotação", icone: PencilSimple, aoTocar: () => void nav({ to: "/estoque/cotacoes/$id/editar", params: { id } }) } : undefined,
    mais.length > 0 ? { rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setFolha(true) } : undefined,
  ];

  const rodape = podeGerar ? (
    <RodapeTarefa
      resumo={{
        rotulo: modoAtual === "melhor_preco" ? "Itens selecionados" : (fornEscolhido?.fornecedor_nome ?? "Selecionado"),
        valor: v.custoOculto ? "—" : brl(totalSelecionado),
      }}
      acao={{
        id: `gerar-${modoAtual}-${fornEscolhido?.fornecedor_id ?? "melhor"}`,
        testid: modoAtual === "melhor_preco" ? "gerar-melhor" : undefined,
        rotulo: modoAtual === "melhor_preco" && fornecedoresNoMelhor > 1 ? "Gerar compras" : "Gerar compra",
        icone: ShoppingCart,
        aoTocar: () => v.gerar(modoAtual, fornEscolhido?.fornecedor_id),
        carregando: v.gerando,
        rotuloCarregando: "Gerando…",
      }}
    />
  ) : podeEditar && respondidos.length === 0 ? (
    <RodapeTarefa
      acao={{
        id: "enviar-cotacao",
        testid: "reenviar",
        rotulo: c.enviada_em ? "Reenviar aos fornecedores" : "Enviar aos fornecedores",
        icone: EnvelopeSimple,
        aoTocar: enviar,
        carregando: v.enviando,
        rotuloCarregando: "Enviando…",
      }}
    />
  ) : undefined;

  return (
    <div className="cmp-cel" data-testid="cotacao-ver-celular">
      {v.node}
      {v.gerenteNode}
      <Tela
        nome={`cotacao:${c.id}`}
        topo={
          <Topo
            titulo={`Cotação nº\u00a0${c.numero}`}
            subtitulo={`${contagem(c.respostas, "proposta recebida", "propostas recebidas")} · ${SIT[c.situacao].l}`}
            aoVoltar={voltar}
            acoes={acoesTopo}
          />
        }
        rodape={rodape}
      >
        <p className="cmp-mudo" style={{ paddingInline: 4 }}>
          Emitida em {dataBRd(c.data)}
          {c.prazo && ` · prazo de recebimento ${dataBRd(c.prazo)}`} · {c.loja_nome}
        </p>

        {podeGerar && respondidos.length > 1 && (
          <Pilulas
            rotulo="Seleção para gerar compra"
            opcoes={[
              { valor: "melhor", rotulo: "Melhor preço por item" },
              ...respondidos.map((f) => ({ valor: f.fornecedor_id, rotulo: f.fornecedor_nome })),
            ]}
            valor={modoAtual === "melhor_preco" ? "melhor" : (fornEscolhido?.fornecedor_id ?? null)}
            aoEscolher={(val) => setEscolha(val)}
          />
        )}

        {/* Comparativo por item (desenho `cotacao.webp`) */}
        <div className="cmp-form-bloco" data-testid="comparativo">
          {c.itens.map((it) => {
            const vencedor = fornecedorDoItem(it.id, it.melhor_fornecedor_id);
            const precoVencedor = vencedor?.valores?.[it.id];
            const totalItem = precoVencedor && !v.custoOculto ? parseNum(precoVencedor) * parseNum(it.quantidade) : null;
            return (
              <section key={it.id} className="cel-cartao cmp-cot-cartao">
                <div className="cmp-cot-prod">
                  {/* Foto sem ação de toque: CEL-09A plugará o visualizador compartilhado na junção do lote */}
                  <LinhaProduto
                    como="div"
                    foto={it.foto_id}
                    nome={it.nome}
                    secundaria={it.detalhes || undefined}
                    colunas={[
                      { titulo: "Quantidade", valor: comUnidade(qtd(it.quantidade), it.unidade) },
                      !v.custoOculto && !gerada && { titulo: "Total", valor: totalItem !== null ? brl(totalItem) : "—" },
                    ]}
                  />
                </div>
                <ul className="cmp-cot-forns" aria-label={`Propostas para ${it.nome}`}>
                  {c.fornecedores.map((f) => {
                    const preco = f.valores?.[it.id];
                    const ehMelhor = Boolean(preco && !v.custoOculto && it.melhor_fornecedor_id === f.fornecedor_id);
                    // depois de gerada a compra, a tela não sabe quem foi escolhido: nenhum fornecedor fica marcado
                    const selecionado = !gerada && vencedor?.fornecedor_id === f.fornecedor_id;
                    const podeSelecionarForn = podeGerar && Boolean(f.respondido_em);
                    return (
                      <li key={f.id}>
                        <button
                          type="button"
                          className="cmp-cot-op"
                          disabled={!podeSelecionarForn}
                          aria-pressed={gerada ? undefined : selecionado}
                          onClick={() => setEscolha(f.fornecedor_id)}
                        >
                          {selecionado ? (
                            <RadioButton className="cmp-cot-radio ativo" weight="fill" aria-hidden="true" />
                          ) : (
                            <Circle className="cmp-cot-radio" aria-hidden="true" />
                          )}
                          <span className="cmp-cot-op-nome">
                            <strong>{f.fornecedor_nome}</strong>
                            {!f.respondido_em && <small>{f.enviado_em ? "Aguardando resposta" : "Não enviado"}</small>}
                            {f.compra_situacao.situacao !== "liberado" && (
                              <small data-testid={`cotacao-compra-${f.compra_situacao.situacao}`}>
                                {compraSituacaoLabel[f.compra_situacao.situacao]} para compras
                              </small>
                            )}
                          </span>
                          <span className="cmp-cot-op-fim">
                            {ehMelhor && <span className="cmp-cot-menor">Menor preço</span>}
                            <span className="cmp-cot-preco">{preco && !v.custoOculto ? brl(preco) : "—"}</span>
                          </span>
                        </button>
                      </li>
                    );
                  })}
                </ul>
              </section>
            );
          })}
        </div>

        {/* Resumo por fornecedor: frete, prazo, total, link e geração direta por fornecedor */}
        <Secao titulo="Resumo por fornecedor">
          <div className="cel-cartao">
            {c.fornecedores.map((f, k) => (
              <div key={f.id} className="cmp-cot-resumo-forn">
                <div className="cmp-cartao-topo">
                  <strong>{f.fornecedor_nome}</strong>
                  {f.compra_numero ? (
                    <span className="status s-ok">Compra nº {f.compra_numero}</span>
                  ) : f.compra_situacao.situacao !== "liberado" ? (
                    <span className={`status ${compraSituacaoClass[f.compra_situacao.situacao]}`} title={f.compra_situacao.motivo || undefined}>
                      {compraSituacaoLabel[f.compra_situacao.situacao]} para compras
                    </span>
                  ) : null}
                </div>
                <p className="cmp-mudo">
                  {f.respondido_em ? `Respondeu em ${dataHoraBR(f.respondido_em)}` : f.enviado_em ? "Aguardando resposta" : "Não enviado"}
                </p>
                <dl className="cmp-totais">
                  <div>
                    <dt>Frete</dt>
                    <dd>{f.respondido_em && !v.custoOculto ? brl(f.frete || 0) : "—"}</dd>
                  </div>
                  <div>
                    <dt>Prazo de entrega</dt>
                    <dd>{f.prazo_entrega ? dataBRd(f.prazo_entrega) : "—"}</dd>
                  </div>
                  <div className="cmp-total-linha">
                    <dt>Total{f.respondido_em && !v.custoOculto && v.totais[k] === v.menorTotal ? " · menor total" : ""}</dt>
                    <dd>{f.respondido_em && !v.custoOculto ? brl(f.total) : "—"}</dd>
                  </div>
                </dl>
                <div className="cmp-cot-resumo-acoes">
                  {linkWeb(f.link) && (
                    <a href={linkWeb(f.link)} target="_blank" rel="noreferrer" className="btn" data-testid={`link-${f.fornecedor_nome}`}>
                      Abrir link
                    </a>
                  )}
                  {!f.compra_numero && f.respondido_em && !gerada && can("estoque.compras.criar") && (
                    <button type="button" className="btn" onClick={() => void v.gerar("fornecedor", f.fornecedor_id)} disabled={v.gerando} data-testid={`gerar-${f.fornecedor_nome}`}>
                      <ShoppingCart className="ic" />
                      Gerar compra
                    </button>
                  )}
                </div>
              </div>
            ))}
          </div>
        </Secao>

        {!lerSuporte() && (
          <Recolhivel classe="cmp-recolhivel" titulo="Links dos fornecedores">
            {c.fornecedores.map((f) => (
              <div className="cot-link" key={f.id} data-testid={`validade-${f.fornecedor_nome}`}>
                <b>{f.fornecedor_nome}</b>
                <LinkPublico
                  tipo="cotacao_fornecedor"
                  id={id}
                  fornecedorId={f.fornecedor_id}
                  pode={can("estoque.cotacoes.editar")}
                  aoMudar={() => {
                    void v.qc.invalidateQueries({ queryKey: ["cotacao", id] });
                  }}
                />
              </div>
            ))}
          </Recolhivel>
        )}

        {(c.obs_fornecedor || c.obs_internas) && (
          <Recolhivel classe="cmp-recolhivel" titulo="Observações">
            {c.obs_fornecedor && (
              <div>
                <strong>Para o fornecedor</strong>
                <p className="cmp-pre">{c.obs_fornecedor}</p>
              </div>
            )}
            {c.obs_internas && (
              <div>
                <strong>Internas</strong>
                <p className="cmp-pre cmp-mudo">{c.obs_internas}</p>
              </div>
            )}
          </Recolhivel>
        )}

        <Recolhivel classe="cmp-recolhivel" titulo="Anexos">
          <div data-testid="cotacao-anexos">
            <Anexos entidade="cotacao" id={id} podeEditar={can("estoque.cotacoes.editar")} />
          </div>
        </Recolhivel>

        <FolhaDeAcoes aberta={folha} onFechar={() => setFolha(false)} acoes={mais} />
      </Tela>
    </div>
  );
}
