// Movimentações de estoque no celular (CEL-12, desenho `movs.webp`): livro dia a dia com entradas, saídas e ajustes,
// sinal e palavra, quem fez, loja e documento que abre. A «Posição por produto» (tela atual de saldos) continua acessível em ⋮
// ou direto pelos parâmetros `?visao=posicao` / `?situacao_estoque=`.
import { ArrowsLeftRight, DotsThreeVertical, Export, Package, Plus, Printer, Rows, Storefront } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useId } from "react";
import { diaISO, fmtHora, hojeISO, intervaloDaSemana, type Periodo } from "../../../lib/datas";
import { useDebouncedValor } from "../../../lib/debounce";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { doEndereco, periodoDoEndereco } from "../../../lib/filtro-endereco";
import { brl, dataHoraBR } from "../../../lib/format";
import { useLojas } from "../../../lib/listas-apoio";
import { OQUE } from "../../../lib/nomes-apoio";
import { comUnidade, parseNum, qtd } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { api, useCan, useMe } from "../../../lib/session";
import { useListaPaginada } from "../../../lib/useListaPaginada";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { Folha, FolhaDeAcoes, FolhaDeFiltros, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { BuscaCelular, ListaCelular, porData } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { FornecedorFiltro } from "../../../ui/FornecedorFiltro";
import { juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { Button, Empty } from "../../../ui/ui";
import { nomeGrupo, PERM_VER_CUSTO, useExtras, useGrupos } from "../../itens/comum";
import { VazioPeriodo } from "../comum";
import { consultaDaPosicao, MovimentacoesPainel, useExportarPosicao, usePosicaoDeEstoque } from "../Movimentacoes";
import { destinoDoMovimento, EstadoSemConexao, FiltroPeriodoCelular, FolhaLeitorCodigo, ORIGEM_MOV, textoCusto } from "./comum-celular";
import "./estoque-celular.css";
import type { Schemas } from "@nitrous/api-client";

type Mov = Schemas["MovimentoEstoqueItem"];
type Visao = "movimentacoes" | "posicao";
type AbaMov = "todas" | "entrada" | "saida" | "ajuste";

const semanaAtual = (): Periodo => ({ ...intervaloDaSemana(0, hojeISO()), rotulo: "Esta semana" });

const doLink = () => ({
  q: doEndereco("q"),
  loja_id: doEndereco("loja_id") || doEndereco("loja"),
  grupo_id: doEndereco("grupo_id"),
  ativo: "",
  situacao_estoque: doEndereco("situacao_estoque"),
  fornecedor_id: "",
  fornecedor_nome: "",
  campo_extra_id: "",
  campo_extra_valor: "",
});

export default function MovimentacoesCelular() {
  const can = useCan();
  const verCustos = can(PERM_VER_CUSTO);
  const me = useMe();
  const nav = useNavigate();
  const lojas = useLojas();
  const grupos = useGrupos();
  const extras = useExtras("produto");

  const [visao, setVisao] = useEstadoDaTela<Visao>("mov-cel:visao", () => {
    const v = doEndereco("visao");
    const sit = doEndereco("situacao_estoque");
    return v === "posicao" || sit ? "posicao" : "movimentacoes";
  });
  const [periodo, setPeriodo] = useEstadoDaTela<Periodo>("mov-cel:periodo", () => periodoDoEndereco() ?? semanaAtual());
  const [abaMov, setAbaMov] = useEstadoDaTela<AbaMov>("mov-cel:aba", () => {
    const t = doEndereco("tipo");
    const o = doEndereco("origem");
    if (o === "ajuste") return "ajuste";
    if (t === "entrada" || t === "saida") return t;
    return "todas";
  });
  const [origemFiltro, setOrigemFiltro] = useEstadoDaTela("mov-cel:origem", () => (doEndereco("origem") === "ajuste" ? "" : doEndereco("origem")));

  const { f, setF, q, setQ, aberto: prodAberto, setAberto: setProdAberto, lojaId: lojaEfetiva } = usePosicaoDeEstoque(doLink);
  const busca = useDebouncedValor(q.trim(), 250);
  const { loja_id: lojaId, grupo_id: grupoId, ativo, situacao_estoque: situacaoEstoque, fornecedor_id: fornecedorId, fornecedor_nome: fornecedorNome, campo_extra_id: campoExtraId, campo_extra_valor: campoExtraValor } = f;
  const mudar = (parte: Partial<typeof f>) => setF((x) => ({ ...x, ...parte }));

  const [filtrosAbertos, setFiltrosAbertos] = useEstadoDaTela("mov-cel:filtros-abertos", false);
  const [maisAberto, setMaisAberto] = useEstadoDaTela("mov-cel:mais-acoes", false);
  const [leitorAberto, setLeitorAberto] = useEstadoDaTela("mov-cel:leitor", false);
  const [movAberto, setMovAberto] = useEstadoDaTela<Mov | null>("mov-cel:movimento", null);

  const idLoja = useId();
  const idGrupo = useId();
  const idOrigem = useId();
  const idAtivo = useId();
  const idExtra = useId();

  // Consulta 1: livro dia a dia de movimentações (visão padrão `movs.webp`)
  const tipoQuery = abaMov === "entrada" || abaMov === "saida" ? abaMov : undefined;
  const origemQuery = abaMov === "ajuste" ? "ajuste" : (origemFiltro || undefined);
  const movParams = {
    loja_id: lojaEfetiva || undefined,
    tipo: tipoQuery as "entrada" | "saida" | undefined,
    origem: origemQuery as Schemas["MovimentoEstoqueItem"]["origem"] & ("ajuste" | "compra" | "venda" | "transferencia" | "contagem" | "perda" | "zerar" | "devolucao" | "devolucao_compra" | "estorno_venda" | "estorno_compra" | "estorno_contagem" | "saldo_inicial" | "cadastro" | "estorno_migracao" | undefined),
    de: periodo.de || undefined,
    ate: periodo.ate || undefined,
    q: busca || undefined,
    grupo_id: grupoId || undefined,
    fornecedor_id: fornecedorId || undefined,
  };
  const movLista = useListaPaginada(
    ["movimentacoes-estoque-cel", movParams],
    (page, per_page) => api.call(api.client.GET("/movimentacoes-estoque", { params: { query: { ...movParams, page, per_page } } })),
    { enabled: visao === "movimentacoes" && !!lojaEfetiva },
  );

  // Consulta 2: posição de estoque por produto (visão secundária)
  const posParams = consultaDaPosicao(f, busca, lojaEfetiva);
  const { exportar, baixando, node: exportacaoNode } = useExportarPosicao(posParams);
  const posLista = useListaPaginada(
    ["posicao-cel", posParams],
    (page, per_page) => api.call(api.client.GET("/produtos", { params: { query: { ...posParams, page, per_page, sort: "nome" } } })),
    { enabled: visao === "posicao" && !!lojaEfetiva },
  );
  // erro-silencioso: apenas contadores nos atalhos de situação; os atalhos filtram mesmo sem eles
  const resumoPos = useQuery({
    queryKey: ["posicao-resumo", lojaEfetiva],
    queryFn: () => api.call(api.client.GET("/produtos/resumo", { params: { query: { loja_id: lojaEfetiva || undefined } } })),
    enabled: visao === "posicao" && !!lojaEfetiva,
  });

  const marca = extras.data?.find((e) => /marca/i.test(e.nome));
  const modelo = extras.data?.find((e) => /modelo/i.test(e.nome));
  const extrasLista = [marca, modelo].filter((x): x is NonNullable<typeof x> => !!x);

  const filtrosAtivos =
    (lojaId ? 1 : 0) +
    (grupoId ? 1 : 0) +
    (fornecedorId ? 1 : 0) +
    (visao === "movimentacoes" ? (origemFiltro ? 1 : 0) : (ativo ? 1 : 0) + (campoExtraId ? 1 : 0));

  const limparFiltros = () => {
    mudar({ loja_id: "", grupo_id: "", fornecedor_id: "", fornecedor_nome: "", ativo: "", campo_extra_id: "", campo_extra_valor: "", situacao_estoque: "" });
    setOrigemFiltro("");
    setPeriodo(semanaAtual());
  };

  const acoesMais: AcaoDaFolha[] = [
    {
      rotulo: visao === "movimentacoes" ? "Posição por produto" : "Movimentações dia a dia",
      icone: visao === "movimentacoes" ? Package : Rows,
      aoTocar: () => setVisao((v) => (v === "movimentacoes" ? "posicao" : "movimentacoes")),
    },
    ...(can("itens.produtos.exportar")
      ? [{ rotulo: baixando ? "Exportando…" : "Exportar posição de estoque", icone: Export, aoTocar: () => void exportar() }]
      : []),
    { rotulo: "Gerar etiquetas", icone: Printer, aoTocar: () => void nav({ to: "/itens/etiquetas" }) },
    ...(can("estoque.transferencias.criar") && (lojas.data ?? []).length > 1
      ? [{ rotulo: "Nova transferência", icone: ArrowsLeftRight, aoTocar: () => void nav({ to: "/estoque/transferencias/nova" }) }]
      : []),
    ...(can("estoque.ajustes.criar")
      ? [{ rotulo: "Novo ajuste", icone: Plus, aoTocar: () => void nav({ to: "/estoque/ajustes/novo" }) }]
      : []),
  ];

  const nomeLojaAtual = (lojas.data ?? []).find((l) => l.id === lojaEfetiva)?.nome ?? me.data?.loja_atual?.nome ?? "";
  const subtitulo = visao === "movimentacoes" ? `${periodo.rotulo}${lojaId && nomeLojaAtual ? ` · ${nomeLojaAtual}` : ""}` : `Posição · ${nomeLojaAtual || "Loja atual"}`;

  const movItens = movLista.data?.items ?? [];
  const posItens = posLista.data?.items ?? [];
  const semRedeMov = !movLista.data && (movLista.isPaused || (movLista.isError && ehErroDeRede(movLista.error)));
  const semRedePos = !posLista.data && (posLista.isPaused || (posLista.isError && ehErroDeRede(posLista.error)));
  const destino = movAberto ? destinoDoMovimento(movAberto) : null;

  return (
    <div className="est-cel">
      {exportacaoNode}
      <Tela
        nome={`estoque-movimentacoes-${visao}`}
        topo={
          <Topo
            titulo="Movimentações"
            subtitulo={subtitulo}
            aoTocarSubtitulo={() => setFiltrosAbertos(true)}
            aoVoltar={() => window.history.back()}
            acoes={[
              can("itens.produtos.exportar") ? { rotulo: "Exportar posição de estoque", icone: Export, aoTocar: () => void exportar() } : undefined,
              { rotulo: "Mais ações", icone: DotsThreeVertical, abre: "dialog", aoTocar: () => setMaisAberto(true) },
            ]}
          />
        }
      >
        <ErroApoio consultas={[[lojas, OQUE.lojas], [grupos, OQUE.grupos], [extras, OQUE.extras]]} />

        <BuscaCelular
          rotulo="Produto ou código"
          valor={q}
          aoMudar={setQ}
          aoLerCodigo={() => setLeitorAberto(true)}
          aoFiltrar={() => setFiltrosAbertos(true)}
          filtrosAtivos={filtrosAtivos}
          testid="busca-posicao"
        />

        {visao === "movimentacoes" ? (
          <>
            <div className="est-pilulas">
              <Pilulas
                rotulo="Tipo de movimentação"
                valor={abaMov}
                aoEscolher={(v) => {
                  setAbaMov(v as AbaMov);
                  if (v === "ajuste") setOrigemFiltro(""); // «Ajustes» já é uma origem: a dos filtros deixa de valer
                }}
                opcoes={[
                  { valor: "todas", rotulo: "Todas" },
                  { valor: "entrada", rotulo: "Entradas" },
                  { valor: "saida", rotulo: "Saídas" },
                  { valor: "ajuste", rotulo: "Ajustes" },
                ]}
              />
            </div>

            {semRedeMov ? (
              <EstadoSemConexao aoTentar={() => void movLista.refetch()} />
            ) : (
              <ListaCelular
                consulta={movLista}
                oque="as movimentações de estoque"
                rotulo="Movimentações de estoque"
                itens={movItens}
                chave={(m) => m.id}
                grupos={porData((m: Mov) => diaISO(m.criado_em))}
                paginacao={movLista}
                classeDaLista="lp-lista"
                vazio={
                  <VazioPeriodo
                    periodo={periodo}
                    ultimoEm={movLista.data?.ultimo_em}
                    oque="movimentação de estoque"
                    artigo="a"
                    onVer={setPeriodo}
                    icon={<ArrowsLeftRight className="ic" />}
                    acao={
                      can("estoque.ajustes.criar") && (
                        <Button className="cel-bt primary" onClick={() => void nav({ to: "/estoque/ajustes/novo" })}>
                          Novo ajuste
                        </Button>
                      )
                    }
                  />
                }
                linha={(m) => {
                  const origemRotulo = `${ORIGEM_MOV[m.origem] ?? m.origem}${m.origem_numero ? ` nº ${m.origem_numero}` : ""}`;
                  const entrada = m.tipo === "entrada";
                  const saldoNum = parseNum(m.saldo_apos);
                  return (
                    <li className="lp" data-testid="movimento">
                      <button type="button" className="est-linha-bt" aria-haspopup="dialog" onClick={() => setMovAberto(m)}>
                        <LinhaProduto
                          como="div"
                          foto={m.foto_id}
                          nome={m.item_nome}
                          secundaria={juntar(origemRotulo, fmtHora(m.criado_em), m.loja_nome, m.entidade)}
                          colunas={[
                            {
                              titulo: entrada ? "Entrada" : "Saída",
                              valor: `${entrada ? "+" : "−"}${comUnidade(qtd(m.quantidade), m.unidade_sigla)}`,
                              tom: entrada ? "ok" : "perigo",
                            },
                            {
                              titulo: "Saldo",
                              valor: comUnidade(qtd(m.saldo_apos), m.unidade_sigla),
                              tom: saldoNum <= 0 ? "perigo" : undefined,
                            },
                            verCustos && m.custo_total ? { titulo: "Custo", valor: textoCusto(m.custo_total) } : false,
                          ]}
                        />
                      </button>
                    </li>
                  );
                }}
              />
            )}
          </>
        ) : (
          <>
            <div className="est-pilulas">
              <Pilulas
                rotulo="Situação do estoque"
                valor={situacaoEstoque}
                aoEscolher={(v) => mudar({ situacao_estoque: v })}
                opcoes={[
                  { valor: "", rotulo: "Todos", quantidade: resumoPos.data?.total },
                  { valor: "sem_estoque", rotulo: "Zerado ou negativo", quantidade: resumoPos.data?.sem_estoque },
                  { valor: "com_estoque", rotulo: "Acima de zero", quantidade: resumoPos.data?.com_estoque },
                  { valor: "minimo_alcancado", rotulo: "Mínimo alcançado", quantidade: resumoPos.data?.minimo_alcancado },
                  { valor: "maximo_alcancado", rotulo: "Máximo alcançado", quantidade: resumoPos.data?.maximo_alcancado },
                ]}
              />
            </div>

            {semRedePos ? (
              <EstadoSemConexao aoTentar={() => void posLista.refetch()} />
            ) : (
              <ListaCelular
                consulta={posLista}
                oque="a posição de estoque"
                rotulo="Posição de estoque"
                itens={posItens}
                chave={(p) => p.id}
                paginacao={posLista}
                classeDaLista="lp-lista"
                vazio={<Empty icon={<Package className="ic" />} title="Nenhum produto encontrado" text="Altere os filtros ou cadastre produtos em Cadastros › Produtos." />}
                linha={(p) => {
                  const saldoNum = parseNum(p.estoque);
                  const minNum = parseNum(p.minimo);
                  const custoTotal = p.custo_final == null ? null : Math.max(saldoNum, 0) * parseNum(p.custo_final);
                  return (
                    <li className="lp" data-testid="linha-posicao">
                      <button type="button" className="est-linha-bt" aria-haspopup="dialog" onClick={() => setProdAberto({ id: p.id, nome: p.nome })}>
                        <LinhaProduto
                          como="div"
                          foto={p.foto_id}
                          nome={p.nome}
                          secundaria={juntar(p.codigo, p.grupo_nome || "Sem grupo")}
                          colunas={[
                            {
                              titulo: "Estoque",
                              valor: comUnidade(qtd(p.estoque), p.unidade_sigla),
                              tom: saldoNum <= 0 ? "perigo" : minNum > 0 && saldoNum <= minNum ? "aviso" : undefined,
                            },
                            minNum > 0 ? { titulo: "Mínimo", valor: comUnidade(qtd(p.minimo), p.unidade_sigla) } : false,
                            verCustos ? { titulo: "Custo em estoque", valor: textoCusto(custoTotal) } : false,
                          ]}
                        />
                      </button>
                    </li>
                  );
                }}
              />
            )}
          </>
        )}
      </Tela>

      <FolhaDeAcoes aberta={maisAberto} onFechar={() => setMaisAberto(false)} acoes={acoesMais} />

      <FolhaLeitorCodigo
        aberta={leitorAberto}
        aoFechar={() => setLeitorAberto(false)}
        aoLer={(codigo) => {
          setQ(codigo);
        }}
      />

      <FolhaDeFiltros
        aberta={filtrosAbertos}
        titulo={visao === "movimentacoes" ? "Filtrar movimentações" : "Filtrar posição de estoque"}
        onFechar={() => setFiltrosAbertos(false)}
        onLimpar={limparFiltros}
        onAplicar={() => setFiltrosAbertos(false)}
        rotuloAplicar="Aplicar filtros"
      >
        <div className="est-filtros">
          {visao === "movimentacoes" && (
            <>
              <FiltroPeriodoCelular valor={periodo} aoMudar={setPeriodo} />
              <div className="est-campo">
                <label htmlFor={idOrigem}>Origem</label>
                <select
                  id={idOrigem}
                  value={origemFiltro}
                  onChange={(e) => {
                    setOrigemFiltro(e.target.value);
                    if (e.target.value && abaMov === "ajuste") setAbaMov("todas");
                  }}
                >
                  <option value="">Todas as origens</option>
                  {Object.entries(ORIGEM_MOV).map(([v, l]) => (
                    <option key={v} value={v}>
                      {l}
                    </option>
                  ))}
                </select>
              </div>
            </>
          )}
          {(lojas.data ?? []).length > 0 && (
            <div className="est-campo">
              <label htmlFor={idLoja}>Loja</label>
              <select id={idLoja} value={lojaId} onChange={(e) => mudar({ loja_id: e.target.value })}>
                <option value="">Loja atual</option>
                {(lojas.data ?? []).map((l) => (
                  <option key={l.id} value={l.id}>
                    {l.nome}
                  </option>
                ))}
              </select>
            </div>
          )}
          <div className="est-campo">
            <label htmlFor={idGrupo}>Grupo</label>
            <select id={idGrupo} value={grupoId} onChange={(e) => mudar({ grupo_id: e.target.value })}>
              <option value="">Todos os grupos</option>
              {(grupos.data ?? []).map((g) => (
                <option key={g.id} value={g.id}>
                  {nomeGrupo(g)}
                </option>
              ))}
            </select>
          </div>
          {visao === "posicao" && (
            <div className="est-campo">
              <label htmlFor={idAtivo}>Situação do cadastro</label>
              <select id={idAtivo} value={ativo} onChange={(e) => mudar({ ativo: e.target.value })}>
                <option value="">Todos</option>
                <option value="true">Ativos</option>
                <option value="false">Inativos</option>
              </select>
            </div>
          )}
          <div className="est-grupo">
            <span className="est-rotulo">Fornecedor</span>
            <FornecedorFiltro
              valor={fornecedorId}
              nome={fornecedorNome}
              aoEscolher={(p) => mudar({ fornecedor_id: p.id, fornecedor_nome: p.nome })}
              aoLimpar={() => mudar({ fornecedor_id: "", fornecedor_nome: "" })}
            />
          </div>
          {visao === "posicao" && extrasLista.length > 0 && (
            <div className="est-grupo">
              <div className="est-campo">
                <label htmlFor={idExtra}>Campo extra</label>
                <select id={idExtra} value={campoExtraId} onChange={(e) => mudar({ campo_extra_id: e.target.value })}>
                  <option value="">Nenhum</option>
                  {extrasLista.map((c) => (
                    <option key={c.id} value={c.id}>
                      {c.nome}
                    </option>
                  ))}
                </select>
              </div>
              {campoExtraId && (
                <div className="est-campo">
                  <label htmlFor={`${idExtra}-val`}>Valor do campo extra</label>
                  <input id={`${idExtra}-val`} value={campoExtraValor} onChange={(e) => mudar({ campo_extra_valor: e.target.value })} placeholder="Contém…" />
                </div>
              )}
            </div>
          )}
        </div>
      </FolhaDeFiltros>

      {/* Detalhe da movimentação com abertura do documento e histórico do produto */}
      <Folha
        aberta={!!movAberto}
        titulo={movAberto ? `${ORIGEM_MOV[movAberto.origem] ?? movAberto.origem}${movAberto.origem_numero ? ` nº ${movAberto.origem_numero}` : ""}` : "Movimentação"}
        onFechar={() => setMovAberto(null)}
        testid="folha-movimento"
        rodape={
          movAberto && (
            <RodapeTarefa
              secundaria={{
                rotulo: "Histórico do produto",
                aoTocar: () => {
                  const id = movAberto.item_id;
                  const nome = movAberto.item_nome;
                  setMovAberto(null);
                  setProdAberto({ id, nome });
                },
              }}
              acao={
                destino
                  ? {
                      rotulo: "Abrir documento",
                      aoTocar: () => {
                        setMovAberto(null);
                        void nav(destino as never);
                      },
                    }
                  : {
                      rotulo: "Ver produto",
                      aoTocar: () => {
                        const id = movAberto.item_id;
                        setMovAberto(null);
                        void nav({ to: "/itens/produtos/$id", params: { id } });
                      },
                    }
              }
            />
          )
        }
      >
        {movAberto && (
          <div className="est-filtros">
            <LinhaProduto
              como="div"
              foto={movAberto.foto_id}
              nome={movAberto.item_nome}
              secundaria={movAberto.item_codigo}
              colunas={[
                {
                  titulo: movAberto.tipo === "entrada" ? "Entrada" : "Saída",
                  valor: `${movAberto.tipo === "entrada" ? "+" : "−"}${comUnidade(qtd(movAberto.quantidade), movAberto.unidade_sigla)}`,
                  tom: movAberto.tipo === "entrada" ? "ok" : "perigo",
                },
                {
                  titulo: "Saldo após",
                  valor: comUnidade(qtd(movAberto.saldo_apos), movAberto.unidade_sigla),
                  tom: parseNum(movAberto.saldo_apos) <= 0 ? "perigo" : undefined,
                },
              ]}
            />
            <dl className="est-totais">
              <div>
                <dt>Data e hora</dt>
                <dd>{dataHoraBR(movAberto.criado_em)}</dd>
              </div>
              <div>
                <dt>Loja</dt>
                <dd>
                  <Storefront aria-hidden="true" style={{ verticalAlign: "-2px", marginRight: 4 }} />
                  {movAberto.loja_nome}
                </dd>
              </div>
              {movAberto.entidade && (
                <div>
                  <dt>Responsável / contraparte</dt>
                  <dd>{movAberto.entidade}</dd>
                </div>
              )}
              {verCustos && movAberto.custo_unit && (
                <div>
                  <dt>Custo unitário</dt>
                  <dd>{brl(movAberto.custo_unit)}</dd>
                </div>
              )}
              {verCustos && movAberto.custo_total && (
                <div className="est-total-linha">
                  <dt>Custo total</dt>
                  <dd>{brl(movAberto.custo_total)}</dd>
                </div>
              )}
            </dl>
            {movAberto.descricao && <p className="est-mudo">{movAberto.descricao}</p>}
          </div>
        )}
      </Folha>

      {/* Folha de movimentações de um produto específico */}
      <Folha
        aberta={!!prodAberto}
        titulo={prodAberto?.nome ?? "Movimentações do produto"}
        onFechar={() => setProdAberto(null)}
        testid="folha-mov-produto"
        rodape={
          prodAberto && (
            <>
              {can("estoque.ajustes.criar") && (
                <Button
                  className="cel-bt alto"
                  onClick={() => {
                    const id = prodAberto.id;
                    setProdAberto(null);
                    void nav({ to: "/estoque/ajustes/novo", search: { item: id } as never });
                  }}
                >
                  Ajustar
                </Button>
              )}
              <Button
                className="cel-bt primary alto"
                onClick={() => {
                  const id = prodAberto.id;
                  setProdAberto(null);
                  void nav({ to: "/itens/produtos/$id", params: { id } });
                }}
              >
                Ver produto
              </Button>
            </>
          )
        }
      >
        {prodAberto && <MovimentacoesPainel itemId={prodAberto.id} lojaId={lojaId || undefined} />}
      </Folha>
    </div>
  );
}
