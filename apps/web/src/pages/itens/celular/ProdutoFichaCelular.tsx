// CEL-09A: ficha do produto no celular (desenho produto.webp).
// Mantém todas as abas, campos, permissões e ações de `ItemFicha.tsx`, com custo e margem apenas mediante permissão,
// foto abrindo no `VisorFoto` compartilhado e variações abrindo o `ResumoProdutoFolha`.
import {
  BellRinging,
  CaretRight,
  CheckSquare,
  ClockCounterClockwise,
  DotsThreeVertical,
  PencilSimple,
  Printer,
  Storefront,
  Swap,
  Trash,
} from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { Link, useNavigate, useRouter, useSearch } from "@tanstack/react-router";
import { lazy, Suspense, useMemo, useRef, useState } from "react";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, contagem, dataBR, dataHoraBR, formatarNCM } from "../../../lib/format";
import { estoqueExibido } from "../../../lib/estoque-cor";
import { useConfigGerais } from "../../../lib/gerais";
import { reduzMovimento } from "../../../lib/midia";
import { useLojas } from "../../../lib/listas-apoio";
import { OQUE } from "../../../lib/nomes-apoio";
import { comUnidade, n2, parseNum, qtd, virgula } from "../../../lib/numeros";
import { api, useCan, useMe } from "../../../lib/session";
import { Ficha } from "../../../ui/celular/Ficha";
import { FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { unirUnidade } from "../../../ui/celular/ProdutosPorGrupo";
import { BotaoVender, ResumoProdutoFolha, type PreviaProdutoResumo } from "../../../ui/celular/ResumoProdutoFolha";
import { Secao } from "../../../ui/celular/Secao";
import { useVisorDaTela, type FotoDoVisor } from "../../../ui/celular/VisorFoto";
import { CorpoDaLista } from "../../../ui/CorpoDaLista";
import { ErroApoio, ErroOpcoes, NaoEncontrado, detalheNaoEncontrado } from "../../../ui/ErroCarregar";
import { FotoProduto } from "../../../ui/FotoProduto";
import { LinhaProduto } from "../../../ui/LinhaProduto";
import { Mudancas } from "../../../ui/Mudancas";
import { Empty, Spinner } from "../../../ui/ui";
import { AgendarRetorno } from "../../agenda/AgendarRetorno";
import { useVender } from "../../campo/vender";
import { TarefasDaConta } from "../../agenda/TarefasDaConta";
import { textoExtra } from "../../cadastros/FiltroCampoExtra";
import { CustoProdutoPainel } from "../../estoque/CustoLoja";
import { EsperaModal } from "../../estoque/EsperaModal";
import { MovimentacoesPainel } from "../../estoque/Movimentacoes";
import { ORIGENS, useExtras } from "../comum";
import { ROTULO_ACAO_DESCONHECIDA } from "../../../lib/auditoria-rotulos";
import { ACOES_EVENTOS_ITEM, EmbalagensDaFicha, useExcluirItem } from "../item-ficha-dados";
import { PrecosFornecedor } from "../PrecosFornecedor";
import "./itens-celular.css";

const HistoricoValores = lazy(() => import("../HistoricoValores"));

export default function ProdutoFichaCelular({ id }: { id: string }) {
  // erro-silencioso: só decide se a «Localização» aparece; sem a configuração a ficha fica como com a chave desligada
  const gerais = useConfigGerais();
  const can = useCan();
  const { data: me } = useMe();
  const nav = useNavigate();
  const router = useRouter();
  const { aba: abaPedida } = useSearch({ strict: false }) as { aba?: string };

  // as seções abertas, a folha e a foto ficam no estado da tela: girar o aparelho não as fecha
  const [secMov, setSecMov] = useEstadoDaTela("ficha:mov", false);
  const [secCusto, setSecCusto] = useEstadoDaTela("ficha:custo", () => abaPedida === "custo" && can("relatorios.custos.ver"));
  const [secHist, setSecHist] = useEstadoDaTela("ficha:hist", false);
  const [espera, setEspera] = useEstadoDaTela("ficha:espera", false);
  const [maisAberto, setMaisAberto] = useState(false);
  const [agendarAberto, setAgendarAberto] = useEstadoDaTela("ficha:agendar", false);
  const [, setVisor] = useVisorDaTela();
  const vender = useVender();
  const [resumoVarId, setResumoVarId] = useEstadoDaTela<string | null>("ficha:resumo", null);
  const movRef = useRef<HTMLDetailsElement>(null);

  const lojas = useLojas();
  const extras = useExtras("produto");
  const q = useQuery({
    queryKey: ["produtos", "item", id],
    queryFn: () => api.call(api.client.GET("/produtos/{id}", { params: { path: { id } } })),
  });
  const aCaminho = useQuery({
    queryKey: ["produtos", "a-caminho", id],
    enabled: can("estoque.transferencias.ver"),
    queryFn: () => api.call(api.client.GET("/transferencias-a-caminho", { params: { query: { item_id: id } } })),
  });
  const eventos = useQuery({
    queryKey: ["produtos", "eventos", id],
    enabled: secHist,
    queryFn: () => api.call(api.client.GET("/produtos/{id}/eventos", { params: { path: { id } } })),
  });
  const { excluir: excluirItem, confirmNode } = useExcluirItem("produtos", id);
  const d = q.data;
  const padrao = d?.precos.find((p) => p.padrao) ?? d?.precos[0];
  const caminhoDaLoja = (loja: string) => aCaminho.data?.find((a) => a.loja_id === loja);
  const temCaminho = (aCaminho.data?.length ?? 0) > 0;
  const excluir = () => { if (d) void excluirItem(d.nome); };

  const lojaAtualId = me?.loja_atual?.id ?? "";
  const fotoPrincipal = d?.fotos?.[0]?.id ?? null;

  // as fotos do produto primeiro; depois as fotos próprias das variações
  const fotosVisor = useMemo<FotoDoVisor[]>(() => {
    if (!d) return [];
    const lista: FotoDoVisor[] = d.fotos.map((f) => ({ id: f.id, titulo: d.nome }));
    for (const v of d.possui_variacoes ? d.variacoes : []) {
      if (v.foto_id && !lista.some((x) => x.id === v.foto_id)) lista.push({ id: v.foto_id, titulo: v.variacao, subtitulo: d.nome });
    }
    return lista;
  }, [d]);
  const abrirFoto = (id: string) => setVisor({ fotos: fotosVisor, indice: Math.max(0, fotosVisor.findIndex((f) => f.id === id)) });

  // saldo e mínimo da variação somando as lojas: os mesmos números na linha e no resumo que ela abre
  const totalDaVariacao = (estoque: readonly { atual?: string; minimo?: string }[] | undefined) => {
    const somar = (campo: "atual" | "minimo") => String((estoque ?? []).reduce((s, e) => s + parseNum(e[campo] ?? "0"), 0));
    return { estoque: somar("atual"), minimo: somar("minimo") };
  };
  // N1: a loja com preço próprio vende por ele; o título diz de que loja é, para não se confundir com a tabela padrão
  const precoDaVariacao = (v: { valor?: string; preco_na_loja?: string }) => v.preco_na_loja ?? v.valor ?? padrao?.valor;
  const rotuloDoPreco = (precoNaLoja?: string) => (precoNaLoja ? `Preço na loja ${d?.preco_loja_nome ?? ""}` : "Preço");
  const previaDoResumo: PreviaProdutoResumo | undefined = d && {
    lojaId: "",
    estoqueRotulo: "Estoque total",
    nome: d.nome,
    codigo: d.codigo,
    foto_id: fotoPrincipal,
    unidade_sigla: d.unidade_sigla,
    possui_variacoes: d.possui_variacoes,
    variacoes: d.variacoes.map((v) => ({
      id: v.id ?? "",
      variacao: v.variacao,
      codigo: v.codigo ?? "",
      valor_venda: precoDaVariacao(v),
      ...totalDaVariacao(v.estoque),
      foto_id: v.foto_id ?? fotoPrincipal,
    })),
  };

  // Se 404 explícito, mostra NaoEncontrado (como desktop)
  if (detalheNaoEncontrado(q)) {
    return <NaoEncontrado titulo="Produto não encontrado" voltar="/itens/produtos" />;
  }

  const lojasOrdenadas = d
    ? [...d.lojas].sort((a, b) => Number(b.loja_id === lojaAtualId) - Number(a.loja_id === lojaAtualId))
    : [];

  // saldo da loja: nulo quando a loja não tem registro do produto (ou o usuário não a acessa)
  const saldoDaLoja = (lojaId: string): number | null => {
    if (!d) return null;
    if (d.possui_variacoes) {
      const registros = d.variacoes.flatMap((v) => v.estoque?.filter((e) => e.loja_id === lojaId && e.atual !== "") ?? []);
      return registros.length ? registros.reduce((s, e) => s + parseNum(e.atual ?? "0"), 0) : null;
    }
    const atual = d.lojas.find((l) => l.loja_id === lojaId)?.atual;
    return atual === undefined || atual === "" ? null : parseNum(atual);
  };

  const lojaAtualNome = d?.lojas.find((l) => l.loja_id === lojaAtualId)?.loja_nome ?? me?.loja_atual?.nome ?? "";
  const saldoAtual = saldoDaLoja(lojaAtualId);
  const minAtual = parseNum(d?.lojas.find((l) => l.loja_id === lojaAtualId)?.minimo ?? "0");
  const estHero = saldoAtual === null ? null : estoqueExibido(String(saldoAtual), String(minAtual), d?.unidade_sigla);

  const irMovimentar = () => {
    if (can("estoque.movimentacoes.ver")) {
      setSecMov(true);
      if (movRef.current) {
        movRef.current.open = true;
        movRef.current.scrollIntoView({ behavior: reduzMovimento() ? "auto" : "smooth", block: "start" });
      }
      return;
    }
    void nav({ to: "/estoque/ajustes/novo" as "/estoque/ajustes" });
  };

  const outrasAcoes: AcaoDaFolha[] = d
    ? [
        { rotulo: "Etiqueta", icone: Printer, aoTocar: () => void nav({ to: "/itens/etiquetas", search: { ids: d.id } as never }) },
        ...(can("agenda.editar") ? [{ rotulo: "Agendar tarefa", icone: CheckSquare, aoTocar: () => setAgendarAberto(true) }] : []),
        ...(!d.possui_variacoes && d.ativo && can("vendas.orcamentos.criar|vendas.vendas.criar|estoque.ajustes.criar")
          ? [{ rotulo: "Avisar na chegada do produto", icone: BellRinging, aoTocar: () => setEspera(true) }]
          : []),
        ...(!d.possui_variacoes && d.ativo && can("canais.anuncios.publicar")
          ? [{ rotulo: "Publicar no canal", icone: Storefront, aoTocar: () => void nav({ to: "/canais/anuncios", search: { publicar: d.id } as never }) }]
          : []),
        ...(can("itens.produtos.excluir") ? [{ rotulo: "Excluir", icone: Trash, perigo: true, aoTocar: () => void excluir() }] : []),
      ]
    : [];

  const podeEditar = can("itens.produtos.editar");
  const podeMovimentar = can("estoque.movimentacoes.ver|estoque.ajustes.criar");
  const voltar = () => {
    if (router.history.canGoBack()) router.history.back();
    else void nav({ to: "/itens/produtos", replace: true });
  };

  return (
    <div className="it-cel" data-testid="produto-ficha-celular">
      <Ficha
        nome={`produto:${id}`}
        titulo={d ? unirUnidade(d.nome) : "Produto"}
        subtitulo={d ? [d.codigo, d.grupo_nome || "Sem grupo"].filter(Boolean).join(" · ") : undefined}
        aoVoltar={voltar}
        acoes={outrasAcoes.length ? [{ rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setMaisAberto(true) }] : undefined}
        consulta={q}
        oque="o produto"
        secundaria={podeEditar && podeMovimentar ? { rotulo: "Movimentar", icone: Swap, aoTocar: irMovimentar } : undefined}
        acao={
          podeEditar
            ? { rotulo: "Editar", icone: PencilSimple, aoTocar: () => { void nav({ to: `/itens/produtos/${id}/editar` }); } }
            : podeMovimentar
              ? { rotulo: "Movimentar", icone: Swap, aoTocar: irMovimentar }
              : undefined
        }
      >
        {d && (
          <>
            {/* Cartão principal (desenho produto.webp) */}
            <section className="it-ficha-hero" aria-label="Resumo do produto">
              <button
                type="button"
                className="it-ficha-foto"
                aria-label={`Ampliar a foto de ${d.nome}`}
                disabled={!fotosVisor.length}
                onClick={() => fotosVisor.length && setVisor({ fotos: fotosVisor, indice: 0 })}
                data-testid="ficha-foto"
              >
                <FotoProduto id={fotoPrincipal} nome="" w={320} grande />
              </button>
              <div className="it-ficha-info">
                <div className="it-ficha-bloco">
                  <span className="it-ficha-rotulo">{rotuloDoPreco(d.preco_na_loja)}</span>
                  <strong className="it-ficha-preco">{brl(d.preco_na_loja ?? padrao?.valor ?? d.valor_venda)}</strong>
                  {d.preco_na_loja && padrao && <span className="it-ficha-sub">Tabela {padrao.tabela_nome}: {brl(padrao.valor)}</span>}
                  {d.custo_final != null && padrao?.lucro_pct && (
                    <span className="it-ficha-sub" data-testid="ficha-margem">
                      {d.preco_na_loja ? `Margem na tabela ${padrao.tabela_nome}` : "Margem"} {n2(padrao.lucro_pct)}% · Custo {brl(d.custo_final)}
                    </span>
                  )}
                </div>
                <div className="it-ficha-bloco">
                  <span className="it-ficha-rotulo">{lojaAtualNome ? `Estoque na loja ${lojaAtualNome}` : "Estoque"}</span>
                  <span className="it-ficha-estq" data-tom={estHero?.tom}>
                    {estHero?.texto ?? "—"}
                    {minAtual > 0 ? ` · mínimo de ${qtd(minAtual)}` : ""}
                    {estHero?.baixo && <span className="sr-only"> (estoque baixo)</span>}
                  </span>
                </div>
                <div className="it-ficha-selos">
                  <span>{d.ativo ? "Ativo" : "Inativo"}</span>
                  {d.movimenta_estoque && <span>Movimenta estoque</span>}
                  {d.emite_nota && <span>Emite nota</span>}
                  {d.vendido_separado && <span>Vendido separado</span>}
                  {d.possui_variacoes && <span>Com variações</span>}
                  {d.possui_composicao && <span>Kit</span>}
                </div>
              </div>
            </section>

            {/* produto simples não tem resumo de variação: «Vender» fica na própria ficha */}
            {vender.aoVender && d.ativo && !d.possui_variacoes && (
              <div className="cel-rp-pe">
                <BotaoVender aviso={vender.avisoVender} aoTocar={() => void vender.aoVender(d.id, undefined, d.nome)} />
              </div>
            )}

            <TarefasDaConta origemTipo="item" origemId={d.id} />

            {/* Estoque por loja (sempre à vista, desenho produto.webp) */}
            <Secao titulo="Estoque por loja" resumo={comUnidade(qtd(d.estoque_total), d.unidade_sigla)}>
              <ErroOpcoes q={aCaminho} oque="o estoque a caminho" />
              <ul className="cel-cartao">
                {lojasOrdenadas.map((l) => {
                  const atual = saldoDaLoja(l.loja_id) ?? 0;
                  const min = parseNum(l.minimo ?? "0");
                  const max = parseNum(l.maximo ?? "0");
                  const semAcesso = !d.possui_variacoes && l.atual === "";
                  const baixo = atual > 0 && min > 0 && atual < min;
                  const tom: "perigo" | "aviso" | undefined = semAcesso ? undefined : atual <= 0 ? "perigo" : baixo ? "aviso" : undefined;
                  const c = temCaminho ? caminhoDaLoja(l.loja_id) : undefined;
                  const sitTexto = !d.movimenta_estoque
                    ? "Não controla"
                    : atual <= 0
                      ? "Esgotado"
                      : baixo
                        ? "Abaixo do mínimo"
                        : max > 0 && atual > max
                          ? "Acima do máximo"
                          : "Normal";
                  return (
                    <li key={l.loja_id} className="it-loja-linha">
                      <div className="it-loja-nome">
                        <b>{l.loja_nome}</b>
                        <small>
                          {sitTexto}
                          {min > 0 || max > 0 ? ` · mín. ${qtd(min)} · máx. ${qtd(max)}` : ""}
                          {!d.possui_variacoes && l.disponivel != null && l.disponivel !== "" && parseNum(l.disponivel) !== atual && (
                            <span className={parseNum(l.disponivel) < 0 ? "estq neg" : undefined} data-testid="disponivel-ficha">
                              {" "}· disponível {qtd(l.disponivel)}
                            </span>
                          )}
                          {c && (
                            <span data-testid="a-caminho-valor">
                              {" "}· a receber {qtd(c.quantidade)} (nº {c.numeros.join(", ")})
                            </span>
                          )}
                        </small>
                      </div>
                      <div className="it-loja-dir">
                        <strong data-tom={tom}>
                          {semAcesso ? "—" : comUnidade(qtd(atual), d.unidade_sigla)}
                          {baixo && <span className="sr-only"> (estoque baixo)</span>}
                        </strong>
                        {l.loja_id !== lojaAtualId && atual > 0 && can("estoque.transferencias.criar") && (
                          <Link to="/estoque/transferencias" className="it-loja-transf">
                            Transferir
                          </Link>
                        )}
                      </div>
                    </li>
                  );
                })}
              </ul>
              {d.custo_final != null && (
                <p className="it-ficha-sub">
                  Valor em estoque: <strong className="num">{brl(parseNum(d.estoque_total) * parseNum(d.custo_final))}</strong> (pelo custo final)
                </p>
              )}
              {d.unidade_compra_sigla && d.unidade_compra_sigla !== d.unidade_sigla && (
                <p className="it-ficha-sub">
                  Conversão de unidade: 1 {d.unidade_compra_sigla} na compra = {virgula(d.fator_compra)} {d.unidade_sigla} no estoque.
                </p>
              )}
              {!d.possui_variacoes && <EmbalagensDaFicha id={id} base={d.unidade_sigla} />}
            </Secao>

            {/* Variações (quando houver) */}
            {d.possui_variacoes && (
              <Secao titulo="Variações" resumo={String(d.variacoes.length)}>
                <ul className="cel-cartao lp-lista">
                  {d.variacoes.map((v) => {
                    const total = totalDaVariacao(v.estoque);
                    const est = estoqueExibido(total.estoque, total.minimo, d.unidade_sigla);
                    const fotoVar = v.foto_id ?? fotoPrincipal;
                    return (
                      <LinhaProduto
                        key={v.id}
                        foto={fotoVar}
                        toqueFoto={fotoVar ? { rotulo: `Ampliar a foto de ${v.variacao}`, aoTocar: () => abrirFoto(fotoVar) } : undefined}
                        toque={{ onClick: () => setResumoVarId(v.id ?? null) }}
                        nome={unirUnidade(v.variacao)}
                        secundaria={[v.codigo, v.codigo_barras || "SEM GTIN"].filter(Boolean).join(" · ")}
                        colunas={[
                          { titulo: rotuloDoPreco(v.preco_na_loja), valor: brl(precoDaVariacao(v)) },
                          {
                            titulo: "Estoque total",
                            tom: est.tom,
                            valor: (
                              <>
                                {est.texto}
                                {est.baixo && <span className="sr-only"> (estoque baixo)</span>}
                              </>
                            ),
                          },
                        ]}
                      />
                    );
                  })}
                </ul>
              </Secao>
            )}

            {/* Composição (Kit, quando houver) */}
            {d.possui_composicao && (
              <Secao titulo="Composição" resumo={String(d.componentes.length)}>
                <ul className="cel-cartao lp-lista">
                  {d.componentes.map((c) => {
                    // quantidade-br:ok exibição somente leitura de componente do kit
                    const qtdComp = qtd(c.quantidade);
                    return (
                      <LinhaProduto
                        key={c.item_id}
                        foto={c.foto_id}
                        toqueFoto={{ rotulo: `Ampliar a foto de ${c.nome ?? ""}`, aoTocar: () => { if (c.foto_id) setVisor({ fotos: [{ id: c.foto_id, titulo: c.nome ?? "" }], indice: 0 }); } }}
                        nome={<Link to={`/itens/produtos/${c.item_id}`}>{unirUnidade(c.nome ?? "")}</Link>}
                        colunas={[{ titulo: "Quantidade", valor: qtdComp }]}
                      />
                    );
                  })}
                </ul>
              </Secao>
            )}

            {/* Demais abas de ItemFicha em seções recolhíveis (desenho produto.webp) */}
            <div className="cel-cartao">
              <details className="it-recolhivel">
                <summary>
                  <span>Preços e tabelas</span>
                  <span className="it-recolhivel-fim">
                    {d.precos.length}
                    <CaretRight aria-hidden="true" />
                  </span>
                </summary>
                <div className="it-recolhivel-corpo">
                  {d.custo_final != null && (
                    <dl className="it-ficha-kv">
                      <div>
                        <dt>Custo final</dt>
                        <dd>{brl(d.custo_final)}</dd>
                      </div>
                      <div>
                        <dt>Custo + despesas</dt>
                        <dd>
                          {brl(d.custo)} + {brl(parseNum(d.despesas_acessorias) + parseNum(d.outras_despesas))}
                        </dd>
                      </div>
                      <div>
                        <dt>Custo médio</dt>
                        <dd>{d.custo_medio ? brl(d.custo_medio) : "—"}</dd>
                      </div>
                    </dl>
                  )}
                  <dl className="it-ficha-kv">
                    {d.precos.map((p) => (
                      <div key={p.tabela_id}>
                        <dt>
                          {p.tabela_nome}
                          {p.padrao ? " (Padrão)" : ""}
                          {d.custo_final != null ? ` · margem ${n2(p.lucro_pct)}% (sug. ${n2(p.lucro_sugerido)}%)` : ""}
                        </dt>
                        <dd>{brl(p.valor)}</dd>
                      </div>
                    ))}
                  </dl>
                </div>
              </details>

              <details className="it-recolhivel">
                <summary>
                  <span>Impostos</span>
                  <span className="it-recolhivel-fim">
                    <CaretRight aria-hidden="true" />
                  </span>
                </summary>
                <div className="it-recolhivel-corpo">
                  <dl className="it-ficha-kv">
                    <div><dt>NCM</dt><dd className="mono">{d.ncm ? formatarNCM(d.ncm) : "—"}</dd></div>
                    <div><dt>CEST</dt><dd className="mono">{d.cest || "—"}</dd></div>
                    <div><dt>Origem</dt><dd>{d.origem !== null && d.origem !== undefined ? ORIGENS[d.origem] : "—"}</dd></div>
                    <div><dt>Benefício fiscal</dt><dd>{d.cod_beneficio || "—"}</dd></div>
                    <div><dt>FCI</dt><dd>{d.fci || "—"}</dd></div>
                    <div><dt>Produto específico</dt><dd>{d.produto_especifico === "nao" ? "Não" : d.produto_especifico}</dd></div>
                  </dl>
                  {d.regras_fiscais.length > 0 ? (
                    <dl className="it-ficha-kv">
                      {d.regras_fiscais.map((r, i) => (
                        <div key={i}>
                          <dt>{r.grupo_tributacao}{r.natureza ? ` · ${r.natureza}` : ""}</dt>
                          <dd className="mono">
                            {[r.cfop_interno && `Int. ${r.cfop_interno}`, r.cfop_interestadual && `Interest. ${r.cfop_interestadual}`].filter(Boolean).join(" · ") || "—"}
                          </dd>
                        </div>
                      ))}
                    </dl>
                  ) : (
                    <p className="it-ficha-sub">Este produto não tem regra própria: aplica-se a tributação do grupo ou do NCM.</p>
                  )}
                </div>
              </details>

              <details className="it-recolhivel">
                <summary>
                  <span>Fornecedores</span>
                  <span className="it-recolhivel-fim">
                    {d.fornecedores.length > 0 && d.fornecedores.length}
                    <CaretRight aria-hidden="true" />
                  </span>
                </summary>
                <div className="it-recolhivel-corpo">
                  {d.fornecedores.length > 0 ? (
                    <>
                      <dl className="it-ficha-kv">
                        {d.fornecedores.map((x) => (
                          <div key={x.fornecedor_id}>
                            <dt>
                              <Link to={`/cadastros/fornecedores/${x.fornecedor_id}`}>{x.nome}</Link>
                            </dt>
                            <dd>{x.codigo_no_fornecedor ? `cód. ${x.codigo_no_fornecedor}` : x.telefone || "—"}</dd>
                          </div>
                        ))}
                      </dl>
                      <PrecosFornecedor itemId={d.id} podeEditar={can("itens.produtos.editar")} />
                    </>
                  ) : (
                    <Empty title="Nenhum fornecedor vinculado" text="Vincule fornecedores para agilizar as compras." />
                  )}
                </div>
              </details>

              <details
                ref={movRef}
                className="it-recolhivel"
                open={secMov}
                onToggle={(e) => setSecMov(e.currentTarget.open)}
              >
                <summary>
                  <span>Movimentações</span>
                  <span className="it-recolhivel-fim">
                    <CaretRight aria-hidden="true" />
                  </span>
                </summary>
                <div className="it-recolhivel-corpo">{secMov && <MovimentacoesPainel itemId={id} />}</div>
              </details>

              {!d.possui_variacoes && can("relatorios.custos.ver") && (
                <details
                  className="it-recolhivel"
                  open={secCusto}
                  onToggle={(e) => setSecCusto(e.currentTarget.open)}
                >
                  <summary>
                    <span>Custo por loja</span>
                    <span className="it-recolhivel-fim">
                      <CaretRight aria-hidden="true" />
                    </span>
                  </summary>
                  <div className="it-recolhivel-corpo">{secCusto && <CustoProdutoPainel itemId={id} />}</div>
                </details>
              )}

              <details className="it-recolhivel">
                <summary>
                  <span>Detalhes</span>
                  <span className="it-recolhivel-fim">
                    <CaretRight aria-hidden="true" />
                  </span>
                </summary>
                <div className="it-recolhivel-corpo">
                  <dl className="it-ficha-kv">
                    <div><dt>Código</dt><dd className="mono">{d.codigo}</dd></div>
                    <div><dt>Código de barras</dt><dd className="mono">{d.codigo_barras || "SEM GTIN"}</dd></div>
                    <div><dt>Grupo</dt><dd>{d.grupo_nome || "Sem grupo"}</dd></div>
                    <div>
                      <dt>Unidade</dt>
                      <dd>
                        {d.unidade_compra_sigla && d.unidade_compra_sigla !== d.unidade_sigla
                          ? `${d.unidade_compra_sigla} (compra), com ${virgula(d.fator_compra)} ${d.unidade_sigla}`
                          : d.unidade_sigla || "—"}
                      </dd>
                    </div>
                    {gerais.data?.localizacao_estoque && (
                      <div><dt>Localização</dt><dd data-testid="ficha-localizacao">{d.localizacao || "—"}</dd></div>
                    )}
                    <div><dt>Comissão</dt><dd>{d.comissao_pct ? `${n2(d.comissao_pct)}%` : "—"}</dd></div>
                    <div>
                      <dt>Peso bruto · líquido</dt>
                      <dd>
                        {d.peso_bruto ? `${qtd(d.peso_bruto)} kg` : "—"} · {d.peso_liquido ? `${qtd(d.peso_liquido)} kg` : "—"}
                      </dd>
                    </div>
                    <div>
                      <dt>Dimensões (L×A×C)</dt>
                      <dd>{d.largura || d.altura || d.comprimento ? `${qtd(d.largura)} × ${qtd(d.altura)} × ${qtd(d.comprimento)} cm` : "—"}</dd>
                    </div>
                    {d.aviso_venda && <div><dt>Aviso na venda</dt><dd>{d.aviso_venda}</dd></div>}
                    {d.garantia_meses != null && (
                      <div><dt>Garantia ao cliente</dt><dd>{contagem(d.garantia_meses, "mês", "meses")}</dd></div>
                    )}
                    {d.garantia_fornecedor_meses != null && (
                      <div><dt>Garantia do fornecedor</dt><dd>{contagem(d.garantia_fornecedor_meses, "mês", "meses")}</dd></div>
                    )}
                    {d.controle_lote.ativo && (
                      <div>
                        <dt>Controle de lote</dt>
                        <dd>Ativo ({d.controle_lote.saida.toUpperCase()}, alerta {contagem(d.controle_lote.alerta_dias, "dia", "dias")})</dd>
                      </div>
                    )}
                    {(extras.data ?? []).map((c) => (
                      <div key={c.id}>
                        <dt>{c.nome}</dt>
                        <dd>{textoExtra(d.campos_extras[c.id])}</dd>
                      </div>
                    ))}
                    <div>
                      <dt>Lojas</dt>
                      <dd>{d.lojas.map((l) => l.loja_nome || lojas.data?.find((x) => x.id === l.loja_id)?.nome).join(", ")}</dd>
                    </div>
                    <div><dt>Descrição</dt><dd style={{ whiteSpace: "pre-wrap" }}>{d.descricao || "—"}</dd></div>
                  </dl>
                  <ErroApoio consultas={[[lojas, OQUE.lojas], [extras, OQUE.extras]]} />
                </div>
              </details>

              <details
                className="it-recolhivel"
                open={secHist}
                onToggle={(e) => setSecHist(e.currentTarget.open)}
              >
                <summary>
                  <span>Histórico</span>
                  <span className="it-recolhivel-fim">
                    <CaretRight aria-hidden="true" />
                  </span>
                </summary>
                <div className="it-recolhivel-corpo">
                  {secHist && (
                    <>
                      <Suspense fallback={<Spinner />}>
                        <HistoricoValores rota="produtos" id={id} />
                      </Suspense>
                      <CorpoDaLista q={eventos} oque="o histórico">
                        <ul className="timeline big">
                          {(eventos.data ?? []).map((e) => (
                            <li key={e.id} className="done">
                              <span />
                              <div>
                                {ACOES_EVENTOS_ITEM[e.acao] ?? ROTULO_ACAO_DESCONHECIDA}
                                {e.acao === "atualizado" && !!e.dados && (
                                  <small className="mudancas">{((e.dados as { campos?: string[] }).campos ?? []).join(", ") || "sem alterações"}</small>
                                )}
                                {e.acao === "atualizado" && !!e.dados && <Mudancas dados={e.dados} />}
                                <small>
                                  <ClockCounterClockwise className="ic sm" /> {dataHoraBR(e.criado_em)} · {e.ator_nome || "Sistema"}
                                  {e.canal === "mcp" ? " · via agente de IA (MCP)" : ""}
                                </small>
                              </div>
                            </li>
                          ))}
                        </ul>
                      </CorpoDaLista>
                    </>
                  )}
                </div>
              </details>
            </div>

            <p className="it-ficha-rodape">
              Produto {d.codigo} · criado em {dataBR(d.criado_em)}
              {d.criado_por ? ` por ${d.criado_por}` : ""} · atualizado em {dataBR(d.atualizado_em)}
            </p>
          </>
        )}
      </Ficha>

      {d && espera && <EsperaModal open onClose={() => setEspera(false)} item={{ id: d.id, nome: d.nome }} />}
      {d && (
        <AgendarRetorno
          tipo="tarefa"
          aberto={agendarAberto}
          onFechar={() => setAgendarAberto(false)}
          origemTipo="item"
          origemId={d.id}
          titulo={`Tarefa sobre ${d.nome}`}
        />
      )}
      {d && (
        <ResumoProdutoFolha
          produtoId={resumoVarId ? d.id : null}
          variacaoInicial={resumoVarId}
          previa={previaDoResumo}
          semAbrirFicha
          {...vender}
          onFechar={() => setResumoVarId(null)}
        />
      )}
      <FolhaDeAcoes aberta={maisAberto} titulo="Mais ações" onFechar={() => setMaisAberto(false)} acoes={outrasAcoes} />
      {confirmNode}
    </div>
  );
}
