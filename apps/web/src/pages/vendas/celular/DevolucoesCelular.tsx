// Trocas e devoluções no celular (CEL-08, desenho `devolucao.webp`):
// lista por data com busca e filtros em folha, detalhe em folha, e assistente em 2 passos com stepper e forma de restituição.
import { ArrowsDownUp, Check, Copy, MagnifyingGlass, Minus, Plus, Ticket } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { useRef, useState } from "react";
import { diaISO, fmtDataHora } from "../../../lib/datas";
import { useDebouncedValor } from "../../../lib/debounce";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, digits, plural } from "../../../lib/format";
import { useFormatosGerais } from "../../../lib/gerais";
import { decimalEditavel, parseNum } from "../../../lib/numeros";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { useCan } from "../../../lib/session";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { Folha, FolhaDeFiltros } from "../../../ui/celular/Folha";
import { Linha, type Tom } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular, porData, TotalDaLista } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroCarregar, erroDoDetalhe } from "../../../ui/ErroCarregar";
import { useLayer } from "../../../ui/layers";
import { comUnidade, juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { Button, Empty, Field, Input, Spinner } from "../../../ui/ui";
import { radiosTeclado } from "../../../ui/useAbasTeclado";
import { useCopiar } from "../../../ui/useCopiar";
import { NotaDaDevolucao } from "../../fiscal/NotaDaDevolucao";
import { dataBRd } from "../comum";
import { FILTROS_DEVOLUCAO_VAZIOS, TIPO_DEVOLUCAO, useDevolucaoAssistente, useDevolucaoDetalheQuery, useDevolucoesListaQuery, type DevolucaoResumo } from "../devolucoes-regras";
import { BotoesComprovanteVale } from "../Vales";
import "../../../ui/celular/ficha.css";
import "./pos-venda-celular.css";

const OPCOES_TIPO = [
  { valor: "", rotulo: "Todas" },
  { valor: "devolucao", rotulo: "Devoluções" },
  { valor: "troca", rotulo: "Trocas" },
] as const;

export function DevolucoesListaCelular() {
  const can = useCan();
  const nav = useNavigate();
  const fmt = useFormatosGerais();
  const [detalhe, setDetalhe] = useEstadoDaTela<string | null>("devolucoes:detalhe", () => new URLSearchParams(window.location.search).get("devolucao"));
  const dev = useDevolucaoDetalheQuery(detalhe);
  const [q, setQ] = useEstadoDaTela("devolucoes:busca", "");
  const busca = useDebouncedValor(q, 250);
  const [f, setF] = useEstadoDaTela("devolucoes:filtros", FILTROS_DEVOLUCAO_VAZIOS);
  const lista = useDevolucoesListaQuery(busca, f);
  const [filtrosAberto, setFiltrosAberto] = useState(false);
  const [rascunho, setRascunho] = useState(f);
  const itens = lista.data?.items ?? [];
  const total = lista.data?.total ?? 0;
  const ativos = [f.pedido_numero, f.de, f.ate, f.valor_de, f.valor_ate].filter(Boolean).length;

  const abrirFiltros = () => {
    setRascunho(f);
    setFiltrosAberto(true);
  };
  const aplicarFiltros = () => {
    setF(rascunho);
    setFiltrosAberto(false);
  };
  const limparFiltros = () => {
    const limpo = { ...FILTROS_DEVOLUCAO_VAZIOS, tipo: f.tipo };
    setRascunho(limpo);
    setF(limpo);
    setFiltrosAberto(false);
  };

  const acaoNova = can("vendas.devolucoes.criar") ? (
    <Link to="/vendas/devolucoes/nova" className="btn primary cel-bt largo" data-testid="nova-devolucao">
      <Plus aria-hidden="true" />
      Nova devolução
    </Link>
  ) : null;

  return (
    <div className="c8-cel">
      <Tela
        nome="devolucoes"
        topo={
          <Topo
            titulo="Trocas e devoluções"
            acoes={[
              can("vendas.vales.ver") ? { rotulo: "Vale-compras", icone: Ticket, aoTocar: () => void nav({ to: "/vendas/vale-compras" }) } : undefined,
            ]}
          />
        }
      >
        <BuscaCelular rotulo="Cliente, código ou nº da venda" valor={q} aoMudar={setQ} aoFiltrar={abrirFiltros} filtrosAtivos={ativos} />
        <Pilulas rotulo="Tipo de movimentação" opcoes={OPCOES_TIPO} valor={f.tipo as "" | "devolucao" | "troca"} aoEscolher={(tipo) => setF({ ...f, tipo })} />
        {itens.length > 0 && acaoNova}
        {lista.data && total > 0 && (
          <TotalDaLista rotulo={`${total} ${plural(total, "registro", "registros")}`} valor={brl(lista.data.soma)} />
        )}
        <ListaCelular
          consulta={lista}
          oque="as devoluções"
          rotulo="Trocas e devoluções"
          itens={itens}
          chave={(d) => d.id}
          grupos={porData<DevolucaoResumo>((d) => diaISO(d.devolvido_em), (d) => d.valor)}
          vazio={
            <Empty
              icon={<ArrowsDownUp className="ic" />}
              title="Nenhuma troca ou devolução"
              text="Selecione uma venda para registrar devolução ou troca de itens. O estoque é devolvido e o valor é restituído em dinheiro ou em vale-compra."
              action={acaoNova}
            />
          }
          linha={(d) => {
            const destinoTexto = d.destino === "vale" ? (d.vale_codigo ? `Vale ${d.vale_codigo}` : "Abatimento") : "Dinheiro";
            const tom: Tom = d.tipo === "troca" ? "info" : "sucesso";
            return (
              <Linha
                testid="linha-devolucao"
                titulo={d.cliente_nome || "Consumidor"}
                secundaria={[`Nº ${d.codigo}`, `Venda nº ${d.pedido_numero}`, d.loja_nome].filter(Boolean).join(" · ")}
                valor={brl(d.valor)}
                situacao={{ texto: `${TIPO_DEVOLUCAO[d.tipo]} · ${destinoTexto}`, tom }}
                seta
                aoTocar={() => setDetalhe(d.id)}
              />
            );
          }}
        />
      </Tela>

      <FolhaDeFiltros aberta={filtrosAberto} onFechar={() => setFiltrosAberto(false)} onLimpar={limparFiltros} onAplicar={aplicarFiltros}>
        <div className="c8-pilha">
          <Field label="Número da venda">
            <Input className="num" inputMode="numeric" value={rascunho.pedido_numero} onChange={(e) => setRascunho({ ...rascunho, pedido_numero: digits(e.target.value) })} placeholder="Ex.: 1045" aria-label="Número da venda" />
          </Field>
          <div className="c8-par">
            <Field label="Devolvido de">
              <Input type="date" value={rascunho.de} onChange={(e) => setRascunho({ ...rascunho, de: e.target.value })} aria-label="Devolvido de" />
            </Field>
            <Field label="Devolvido até">
              <Input type="date" value={rascunho.ate} onChange={(e) => setRascunho({ ...rascunho, ate: e.target.value })} aria-label="Devolvido até" />
            </Field>
          </div>
          <div className="c8-par">
            <Field label="Valor de">
              <Input className="num" inputMode="decimal" value={rascunho.valor_de} onChange={(e) => setRascunho({ ...rascunho, valor_de: e.target.value })} placeholder="0,00" aria-label="Valor de" />
            </Field>
            <Field label="Valor até">
              <Input className="num" inputMode="decimal" value={rascunho.valor_ate} onChange={(e) => setRascunho({ ...rascunho, valor_ate: e.target.value })} placeholder="0,00" aria-label="Valor até" />
            </Field>
          </div>
        </div>
      </FolhaDeFiltros>

      <Folha aberta={Boolean(detalhe)} onFechar={() => setDetalhe(null)} titulo={dev.data ? `${TIPO_DEVOLUCAO[dev.data.tipo]} nº ${dev.data.codigo}` : "Devolução"}>
        {erroDoDetalhe(dev) ? (
          <ErroCarregar q={dev} oque="a devolução" />
        ) : dev.isError ? (
          <Empty title="Devolução não encontrada" />
        ) : !dev.data ? (
          <Spinner />
        ) : (
          <div className="c8-pilha">
            <dl className="cel-cartao cel-dados">
              <div>
                <dt>Venda</dt>
                <dd>
                  <Link to="/vendas/$id" params={{ id: dev.data.pedido_id }} className="c8-link-inline">
                    Nº {dev.data.pedido_numero}
                  </Link>
                </dd>
              </div>
              <div>
                <dt>Cliente</dt>
                <dd>{dev.data.cliente_nome || "Consumidor"}</dd>
              </div>
              <div>
                <dt>Devolvido em</dt>
                <dd>{fmtDataHora(dev.data.devolvido_em)}</dd>
              </div>
              <div>
                <dt>Valor</dt>
                <dd>{brl(dev.data.valor)}</dd>
              </div>
            </dl>
            <Secao titulo="Produtos devolvidos">
              <ul className="cel-cartao lp-lista">
                {dev.data.itens.map((it) => (
                  <LinhaProduto
                    key={it.ordem}
                    foto={it.foto_id}
                    nome={it.nome}
                    colunas={[
                      { titulo: "Quantidade", valor: comUnidade(fmt.qtd(it.quantidade), it.unidade) },
                      { titulo: "Preço", valor: fmt.valorUnit(it.valor_unit) },
                      { titulo: "Total", valor: brl(it.valor) },
                    ]}
                  />
                ))}
              </ul>
            </Secao>
            <NotaDaDevolucao key={dev.data.id} tipo="venda" id={dev.data.id} notaId={dev.data.nota_fiscal_id} />
          </div>
        )}
      </Folha>
    </div>
  );
}

/** Nova troca ou devolução no celular (desenho `devolucao.webp`). */
export function DevolucaoNovaCelular({ numeroInicial = "" }: { numeroInicial?: string }) {
  const fmt = useFormatosGerais();
  const [copiarComAviso] = useCopiar();
  const can = useCan();
  const nav = useNavigate();
  const passo2Ref = useRef<HTMLDivElement>(null);
  const numeroRef = useRef<HTMLInputElement>(null);
  const {
    por, setPor, tipo, trocaTipo, numero, setNumero, serie, setSerie, pedeSerie, setPedeSerie,
    venda, setVenda, erro, setErro, qtds, setQtds, destino, setDestino, obs, setObs,
    enviando, buscando, feita, abrindo, sujo, gerenteNode,
    porNota, linhas, estimado, escolhidos, buscar, confirmar, abrirVendaNova,
  } = useDevolucaoAssistente(numeroInicial);
  const saida = useSaidaSegura(sujo);

  const voltarPasso1 = () => {
    setVenda(null);
    setErro("");
  };
  // o «voltar» do aparelho desce da etapa 2 para a etapa 1 antes de sair da tela
  useLayer(Boolean(venda && !feita), passo2Ref, voltarPasso1, false, true);

  const alterarQtd = (ordem: number, disponivel: string, delta: number) => {
    const atual = parseNum(qtds[ordem] ?? "") || 0;
    const max = parseNum(disponivel) || 0;
    const prox = Math.max(0, Math.min(max, atual + delta));
    setQtds((prev) => ({ ...prev, [ordem]: prox === 0 ? "" : decimalEditavel(prox, 0) }));
  };

  const irParaQuantidades = () => {
    const campo = passo2Ref.current?.querySelector<HTMLInputElement>(".c8-stepper-in");
    campo?.scrollIntoView({ block: "center" });
    campo?.focus();
  };

  if (feita) {
    return (
      <div className="c8-cel">
        <Tela
          nome="devolucao-feita"
          topo={<Topo titulo={`${TIPO_DEVOLUCAO[feita.tipo]} registrada`} subtitulo={`Venda nº ${feita.pedido_numero}`} aoVoltar={() => void nav({ to: "/vendas/devolucoes", replace: true })} />}
        >
          <div className="c8-pilha" data-testid="devolucao-feita">
            <div className="c8-bloco">
              <h2>
                <Check className="ic" aria-hidden="true" /> {TIPO_DEVOLUCAO[feita.tipo]} nº {feita.codigo} registrada
              </h2>
              <p className="c8-mudo">
                Venda nº {feita.pedido_numero} · <b className="num">{brl(feita.valor)}</b> · {feita.estoque_devolvido ? "estoque devolvido" : "a venda não tinha baixado o estoque"}
              </p>
              {Number(feita.abatido) > 0 && <p className="c8-mudo">Abatido das contas a receber: {brl(feita.abatido)}.</p>}
              {Number(feita.a_devolver) === 0 ? (
                <p className="c8-mudo">Não há valor a devolver ao cliente.</p>
              ) : feita.destino === "estorno" ? (
                <p className="c8-mudo">Devolva o valor em dinheiro ao cliente. A saída foi lançada no Financeiro como pagamento da devolução.</p>
              ) : (
                <>
                  <p className="c8-mudo">Vale-compra gerado. O cliente usa este código como forma de pagamento (Vale-compra) na venda.</p>
                  <div className="c8-cod-vale" data-testid="codigo-vale">{feita.vale_codigo}</div>
                  <p className="c8-mudo">Saldo: <b className="num">{brl(feita.vale_saldo)}</b></p>
                  <Button
                    type="button"
                    className="cel-bt largo"
                    onClick={() => copiarComAviso(feita.vale_codigo, { ok: "Código do vale copiado", falha: "Não foi possível copiar o código. Selecione o texto e copie manualmente." })}
                  >
                    <Copy aria-hidden="true" />
                    Copiar código
                  </Button>
                  {feita.vale_id && (
                    <div className="c8-linha-acoes">
                      <BotoesComprovanteVale id={feita.vale_id} />
                    </div>
                  )}
                </>
              )}
            </div>
            <div className="c8-pilha">
              {feita.tipo === "troca" && feita.vale_codigo && can("vendas.vendas.criar") && (
                <Button type="button" className="cel-bt primary alto largo" carregando={abrindo} onClick={abrirVendaNova} data-testid="abrir-venda-credito">
                  Abrir nova venda com este crédito
                </Button>
              )}
              {feita.tipo === "troca" && feita.vale_codigo && (
                <Button
                  type="button"
                  className="cel-bt largo"
                  onClick={() => nav({ to: "/vendas/novo", search: { vale: feita.vale_codigo, cliente: feita.cliente_id ?? undefined, clienteNome: feita.cliente_nome || undefined } as never })}
                  data-testid="vender-com-vale"
                >
                  Vender com este vale
                </Button>
              )}
              {(feita.lancou_financeiro ? can("financeiro.pagar.ver") : can("financeiro.receber.ver")) && (
                <Link
                  className="btn cel-bt largo"
                  to={feita.lancou_financeiro ? "/financeiro/contas-a-pagar" : "/financeiro/contas-a-receber"}
                  search={{ origem: feita.lancou_financeiro ? "devolucao" : "venda", origem_id: feita.lancou_financeiro ? feita.id : feita.pedido_id } as never}
                >
                  Ver no financeiro
                </Link>
              )}
              <NotaDaDevolucao tipo="venda" id={feita.id} notaId={feita.nota_fiscal_id} />
              <Link to="/vendas/devolucoes" className="btn cel-bt largo">
                Ver devoluções
              </Link>
            </div>
          </div>
        </Tela>
      </div>
    );
  }

  if (!venda) {
    return (
      <div className="c8-cel">
        {saida.node}
        {gerenteNode}
        <Tela
          nome="devolucao-nova-1"
          topo={<Topo titulo="Nova troca ou devolução" subtitulo="Etapa 1 de 2 · Selecionar a venda" aoVoltar={() => void nav({ to: "/vendas/devolucoes", replace: true })} />}
          rodape={
            <RodapeTarefa
              acao={{
                rotulo: "Buscar venda",
                icone: MagnifyingGlass,
                testid: "buscar-venda",
                carregando: buscando,
                rotuloCarregando: "Buscando…",
                falta: numero.trim() ? null : { texto: "Informe o número", ir: () => numeroRef.current?.focus() },
                aoTocar: () => buscar(),
              }}
            />
          }
        >
          <div className="c8-bloco">
            <h2>Selecione a venda devolvida à loja</h2>
            <Field label="Buscar pedido por" req>
              <select
                value={por}
                onChange={(e) => {
                  setPor(e.target.value);
                  setNumero("");
                  setSerie("");
                  setPedeSerie(false);
                  setErro("");
                }}
                aria-label="Buscar pedido por"
                data-testid="buscar-por"
              >
                <option value="venda">Número da venda</option>
                <option value="nfe">NF-e</option>
                <option value="nfce">NFC-e</option>
              </select>
            </Field>
            <Field label="Tipo de movimentação" req>
              <select value={tipo} onChange={(e) => trocaTipo(e.target.value as "devolucao" | "troca")} aria-label="Tipo de movimentação">
                <option value="devolucao">Devolução</option>
                <option value="troca">Troca</option>
              </select>
            </Field>
            <Field label={porNota ? "Número ou chave de acesso" : "Número"} req error={erro}>
              <Input
                ref={numeroRef}
                className="num"
                inputMode={porNota ? "text" : "numeric"}
                value={numero}
                onChange={(e) => {
                  setNumero(porNota ? e.target.value.toUpperCase().replace(/[^0-9A-Z/-]/g, "") : digits(e.target.value));
                  setSerie("");
                  setPedeSerie(false);
                }}
                onKeyDown={(e) => e.key === "Enter" && (e.preventDefault(), void buscar())}
                aria-label={porNota ? `Número ou chave de acesso da ${por === "nfe" ? "NF-e" : "NFC-e"}` : "Número da venda"}
                placeholder={porNota ? "Número ou 44 dígitos da chave" : "Ex.: 1045"}
                data-testid="numero-venda"
              />
            </Field>
            {porNota && pedeSerie && (
              <Field label="Série" req>
                <Input className="num" inputMode="numeric" value={serie} onChange={(e) => setSerie(digits(e.target.value))} onKeyDown={(e) => e.key === "Enter" && (e.preventDefault(), void buscar())} aria-label="Série da nota" data-testid="serie-nota" />
              </Field>
            )}
            {porNota && (
              <p className="c8-mudo" data-testid="msg-leitor">
                Use o leitor de código de barras na chave da nota (ou cole os 44 caracteres), ou digite o número. Apenas notas autorizadas são aceitas.
              </p>
            )}
            <p className="c8-mudo">Na troca, o valor dos itens é convertido em vale-compra para pagar a nova venda. Na devolução, selecione entre dinheiro e vale.</p>
          </div>
        </Tela>
      </div>
    );
  }

  const rotuloDestino = tipo === "troca" || destino === "vale" ? "Vale-compra" : "Estorno em dinheiro";

  return (
    <div className="c8-cel" ref={passo2Ref}>
      {saida.node}
      {gerenteNode}
      <Tela
        nome="devolucao-nova-2"
        topo={
          <Topo
            titulo={TIPO_DEVOLUCAO[tipo]}
            subtitulo={`Venda ${venda.numero} · ${venda.cliente_nome || "Consumidor"}`}
            aoVoltar={voltarPasso1}
          />
        }
        rodape={
          venda.pode_devolver ? (
            <RodapeTarefa
              resumo={{ rotulo: rotuloDestino, valor: brl(estimado) }}
              acao={{
                rotulo: tipo === "troca" ? "Concluir troca" : "Concluir devolução",
                testid: "confirmar-devolucao",
                carregando: enviando,
                rotuloCarregando: "Registrando…",
                falta: escolhidos.length > 0 ? null : { texto: "Informe as quantidades", ir: irParaQuantidades },
                aoTocar: confirmar,
              }}
            />
          ) : (
            <RodapeTarefa acao={{ rotulo: "Buscar outra venda", aoTocar: () => void voltarPasso1() }} />
          )
        }
      >
        <h2 className="sr-only">{TIPO_DEVOLUCAO[tipo]} da venda nº {venda.numero}</h2>
        <dl className="cel-cartao cel-dados">
          <div><dt>Data</dt><dd>{dataBRd(venda.data)}</dd></div>
          <div><dt>Total da venda</dt><dd>{brl(venda.total)}</dd></div>
          <div><dt>Já devolvido</dt><dd>{brl(venda.ja_devolvido)}</dd></div>
          <div><dt>Situação</dt><dd>{venda.situacao_nome}</dd></div>
        </dl>

        {!venda.pode_devolver ? (
          <div className="c8-aviso erro" role="alert">{venda.motivo}</div>
        ) : (
          <>
            {!venda.estoque_lancado && (
              <div className="c8-aviso" role="note">
                Esta venda não baixou o estoque: apenas o valor é devolvido; o estoque não é alterado.
              </div>
            )}
            <Secao titulo="Produtos devolvidos">
              <ul className="cel-cartao lp-lista">
                {linhas.map((l) => {
                  const disp = parseNum(l.disponivel) || 0;
                  const atual = parseNum(qtds[l.ordem] ?? "") || 0;
                  return (
                    <LinhaProduto
                      key={l.ordem}
                      foto={l.foto_id}
                      nome={l.nome}
                      secundaria={juntar(l.codigo, l.variacao, parseNum(l.devolvido) > 0 ? `Já devolvido: ${fmt.qtd(l.devolvido)}` : null)}
                      colunas={[
                        { titulo: "Quantidade vendida", valor: comUnidade(fmt.qtd(l.vendido), l.unidade) },
                        { titulo: "Preço", valor: fmt.valorUnit(l.valor_unit) },
                      ]}
                      controle={
                        disp > 0 ? (
                          <div className="c8-dev-ctrl">
                            <div className="c8-stepper">
                              <button type="button" className="c8-stepper-bt" aria-label={`Diminuir quantidade de ${l.nome}`} disabled={atual <= 0} onClick={() => alterarQtd(l.ordem, l.disponivel, -1)}>
                                <Minus size={16} aria-hidden="true" />
                              </button>
                              <input
                                className="c8-stepper-in"
                                inputMode="decimal"
                                value={qtds[l.ordem] ?? ""}
                                placeholder="0"
                                onChange={(e) => setQtds({ ...qtds, [l.ordem]: e.target.value })}
                                aria-label={`Quantidade a devolver de ${l.nome}`}
                              />
                              <button type="button" className="c8-stepper-bt" aria-label={`Aumentar quantidade de ${l.nome}`} disabled={atual >= disp} onClick={() => alterarQtd(l.ordem, l.disponivel, 1)}>
                                <Plus size={16} aria-hidden="true" />
                              </button>
                            </div>
                            <button
                              type="button"
                              className="c8-tudo-bt"
                              onClick={() => setQtds({ ...qtds, [l.ordem]: decimalEditavel(l.disponivel, 0) })}
                              aria-label={`Devolver tudo de ${l.nome}`}
                            >
                              Tudo ({fmt.qtd(l.disponivel)})
                            </button>
                          </div>
                        ) : (
                          <span className="c8-mudo">Já devolvido</span>
                        )
                      }
                    />
                  );
                })}
              </ul>
            </Secao>

            <Secao titulo="Forma de restituição">
              <div className="c8-destinos" role="radiogroup" aria-label="Destino do valor" {...radiosTeclado()}>
                <button
                  type="button"
                  role="radio"
                  className="c8-destino"
                  aria-checked={destino === "vale" || tipo === "troca"}
                  onClick={() => setDestino("vale")}
                  data-testid="destino-vale"
                >
                  Vale-compra
                </button>
                <button
                  type="button"
                  role="radio"
                  className="c8-destino"
                  aria-checked={destino === "estorno" && tipo !== "troca"}
                  disabled={tipo === "troca"}
                  onClick={() => setDestino("estorno")}
                  data-testid="destino-estorno"
                >
                  Estorno em dinheiro
                </button>
              </div>
              <p className="c8-mudo">
                {tipo === "troca"
                  ? "Na troca, o valor é sempre convertido em vale-compra para pagar a nova venda."
                  : destino === "vale"
                    ? "Gera um vale com código e saldo para o cliente usar em compras futuras."
                    : "Gera uma saída em dinheiro no Financeiro (contas a pagar), vinculada à devolução."}
              </p>
            </Secao>

            <div className="c8-bloco">
              <Field label="Observação">
                <Input value={obs} onChange={(e) => setObs(e.target.value)} maxLength={300} placeholder="Motivo ou observação da devolução" aria-label="Observação da devolução" />
              </Field>
              {erro && <p className="erro-txt" role="alert">{erro}</p>}
            </div>
          </>
        )}
      </Tela>
    </div>
  );
}
