// Tela genérica de relatório no celular (CEL-16A): desenho `relatorio.webp`.
// Número principal primeiro, gráficos legíveis em 360 px com alternativa textual, tabela em cartões (ou rolagem contida
// na própria caixa), filtros em folha, e exportar/imprimir/agendar/colunas no rodapé e em «Mais ações».
import { ehProblema, type Schemas } from "@nitrous/api-client";
import {
  CalendarCheck,
  CaretDown,
  CaretUp,
  Columns,
  DotsThreeVertical,
  Export,
  FileXls,
  Funnel,
  MagnifyingGlass,
  Megaphone,
  Printer,
  Rows,
  Star,
  Table,
  UsersThree,
} from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { useId } from "react";
import { fmtDataHoraSeg } from "../../../lib/datas";
import { msgErroLeitura } from "../../../lib/erro";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl } from "../../../lib/format";
import { compacto, numeroAte, virgula } from "../../../lib/numeros";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { AnelPorcento } from "../../../ui/AnelPorcento";
import { ErroOpcoes } from "../../../ui/ErroCarregar";
import { CelulaProduto } from "../../../ui/LinhaProduto";
import { BotoesPagina } from "../../../ui/Paginacao";
import { SelectBusca } from "../../../ui/SelectBusca";
import { Button, Empty, Field, Input, Select, Tabs } from "../../../ui/ui";
import { EstadoSemConexao14b, proporcao } from "../../financeiro/celular/comum-14b";
import { AgingGrafico } from "../Aging";
import { AgendarEnvio } from "../AgendarEnvio";
import { useCatalogo, type RelatorioColuna, type RelatorioInfo } from "../comum";
import { useRelatoriosFavoritos } from "../hubRegras";
import {
  Celula,
  GerarAjusteIntegridade,
  INTEGRIDADE_OCULTAS,
  negativoVermelho,
  SELO_CLASSE,
  useRelatorio,
  valorCartao,
} from "../relatorioRegras";
import "./relatorios-celular.css";

type Grafico = Schemas["RelatorioGrafico"];
type Bloco = Schemas["RelatorioBloco"];

const COLUNAS_DE_NOME = ["nome", "cliente", "fornecedor", "produto", "entidade", "conta", "plano"];

/** Gráfico de Pareto adaptado para 360 px: SVG compacto + barras proporcionais por item + resumo em texto acessível. */
function ParetoCelular({ g }: { g: Grafico }) {
  const pts = g.pontos;
  const W = 360;
  const H = 190;
  const pl = 42;
  const pr = 34;
  const pt = 12;
  const pb = 26;
  const max = Math.max(1, ...pts.map((p) => Number(p.valor)));
  const larg = (W - pl - pr) / Math.max(1, pts.length);
  const bw = Math.min(28, Math.max(4, larg * 0.62));
  const cx = (i: number) => pl + larg * i + larg / 2;
  const yv = (v: number) => pt + (H - pt - pb) * (1 - v / max);
  const yp = (p: number) => pt + (H - pt - pb) * (1 - p / 100);
  const linha = pts.map((p, i) => `${i === 0 ? "M" : "L"}${cx(i).toFixed(1)} ${yp(Number(p.acumulado)).toFixed(1)}`).join(" ");
  const total = pts.reduce((s, p) => s + Number(p.valor), 0);

  return (
    <div className="fin14-stack" data-testid="rel-grafico">
      <div className="fin14-cartao">
        <p className="fin14-cartao-titulo">{g.titulo}</p>
        {g.subtitulo && <p className="fin14-mudo">{g.subtitulo}</p>}
        <div className="rel16-graf-svg">
          <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={`${g.titulo}. ${pts.length} itens, total de ${brl(total)}.`}>
            {[0, 50, 100].map((p) => (
              <g key={p}>
                <line className="grid" x1={pl} x2={W - pr} y1={yp(p)} y2={yp(p)} />
                <text x={pl - 5} y={yp(p) + 4} textAnchor="end">{compacto((max * p) / 100)}</text>
                <text x={W - pr + 5} y={yp(p) + 4}>{p}%</text>
              </g>
            ))}
            {pts.map((p, i) => (
              <rect
                key={`${p.rotulo}-${i}`}
                className={`barra c-${p.classe}`}
                x={cx(i) - bw / 2}
                y={yv(Number(p.valor))}
                width={bw}
                height={Math.max(0, yv(0) - yv(Number(p.valor)))}
                rx="3"
                data-testid="rel-barra"
              >
                <title>{`${p.rotulo}: ${brl(p.valor)} · ${p.acumulado}% acumulado · classe ${p.classe}`}</title>
              </rect>
            ))}
            {pts.length > 0 && <path className="acum" d={linha} />}
            {pts.map((p, i) => (
              <circle key={i} className="ponto" cx={cx(i)} cy={yp(Number(p.acumulado))} r="2.5" />
            ))}
          </svg>
        </div>
        <div className="fin14-legenda" aria-hidden="true">
          <span><i className="saldo" /> Valor (A, B, C)</span>
          <span><i style={{ background: "var(--accent)", height: 3 }} /> Percentual acumulado</span>
        </div>
      </div>

      <ul className="cel-cartao fin14-prog-lista" aria-label={`Detalhamento: ${g.titulo}`}>
        {pts.map((p, i) => (
          <li key={`${p.rotulo}-${i}`} className="fin14-prog-item">
            <div className="fin14-prog-topo">
              <span className="fin14-prog-nome">{p.rotulo}</span>
              <span className="fin14-prog-val">{brl(p.valor)}</span>
            </div>
            <div className="fin14-prog-linha">
              <div className="fin14-trilho" aria-hidden="true">
                <i style={{ "--p": proporcao(Number(p.valor), max) } as React.CSSProperties} />
              </div>
              <span className="fin14-prog-pct">{virgula(String(p.acumulado))}%</span>
            </div>
            <div className="fin14-prog-sub">
              <span className={`status ${SELO_CLASSE[p.classe] ?? "s-draft"}`}>Classe {p.classe}</span>
              <span>Acumulado: {virgula(String(p.acumulado))}%</span>
            </div>
          </li>
        ))}
      </ul>

      <Recolhivel titulo="Resumo em texto do gráfico" classe="rel16-alt">
        <ul className="rel16-texto-alt">
          {pts.map((p, i) => (
            <li key={`${p.rotulo}-${i}`}>
              <b>{p.rotulo}</b>: {brl(p.valor)} ({virgula(String(p.acumulado))}% acumulado, classe {p.classe}).
            </li>
          ))}
        </ul>
      </Recolhivel>
    </div>
  );
}

/** Saldo por conta bancária em 360 px: barras proporcionais à maior da página, legenda para ocultar contas e resumo em texto.
 * O servidor pagina e não manda o total de todas as contas: com mais de uma página, o número exibido é o da página. */
function GraficoContasCelular({ linhas, total, pagina, porPagina, paginar }: { linhas: string[][]; total: number; pagina: number; porPagina: number; paginar: (p: number) => void }) {
  const [ocultas, setOcultas] = useEstadoDaTela<number[]>(`rel:contas:ocultas:${linhas.map((l) => l[0]).join("|")}`, []);
  const visiveis = linhas.map((l, i) => ({ nome: l[0], valor: Number(l[1]), bruto: l[1], indice: i }));
  const max = Math.max(1, ...visiveis.map((x) => Math.abs(x.valor)));
  const totalVisivel = visiveis.filter((x) => !ocultas.includes(x.indice)).reduce((s, x) => s + x.valor, 0);
  const paginas = Math.max(1, Math.ceil(total / porPagina));
  const titulo = paginas > 1 ? "Saldo das contas desta página" : "Saldo das contas exibidas";

  return (
    <div className="fin14-stack" data-testid="rel-grafico-contas">
      <div className="fin14-cartao">
        <p className="fin14-cartao-titulo">{titulo}</p>
        <p className={`fin14-hero-valor ${totalVisivel < 0 ? "fin14-neg" : ""}`}>{brl(totalVisivel)}</p>
        <p className="fin14-hero-sub">{visiveis.length - ocultas.length} de {total} {total === 1 ? "conta" : "contas"}</p>
      </div>

      <ul className="cel-cartao fin14-prog-lista" aria-label="Saldo por conta bancária">
        {visiveis.map((x) => {
          if (ocultas.includes(x.indice)) return null;
          const neg = x.valor < 0;
          return (
            <li key={x.indice} className="fin14-prog-item">
              <div className="fin14-prog-topo">
                <span className="fin14-prog-nome">{x.nome}</span>
                <span className={`fin14-prog-val ${neg ? "fin14-neg" : ""}`}>{brl(x.bruto)}</span>
              </div>
              <div className="fin14-prog-linha">
                <div className="fin14-trilho" aria-hidden="true">
                  <i className={neg ? "out" : "in"} style={{ "--p": proporcao(x.valor, max) } as React.CSSProperties} />
                </div>
              </div>
            </li>
          );
        })}
      </ul>

      <div className="rel16-contas-leg" role="group" aria-label="Exibir ou ocultar contas">
        {visiveis.map((x) => (
          <button
            key={x.indice}
            type="button"
            className="btn"
            aria-pressed={!ocultas.includes(x.indice)}
            onClick={() => setOcultas((old) => (old.includes(x.indice) ? old.filter((i) => i !== x.indice) : [...old, x.indice]))}
          >
            <span>
              {x.nome} <span className="rel16-inteiro">({brl(x.bruto)})</span>
            </span>
          </button>
        ))}
      </div>

      {paginas > 1 && (
        <div className="rel16-pager rel-noprint">
          <span>Página {pagina} de {paginas}</span>
          <div className="btns">
            <BotoesPagina pagina={pagina} total={total} tamanho={porPagina} paginar={paginar} rotulos={["Página anterior", "Próxima página"]} />
          </div>
        </div>
      )}

      <Recolhivel titulo="Resumo em texto dos saldos" classe="rel16-alt">
        <ul className="rel16-texto-alt">
          {visiveis.map((x) => (
            <li key={x.indice}>
              <b>{x.nome}</b>: {brl(x.bruto)}{ocultas.includes(x.indice) ? " (oculta)" : ""}.
            </li>
          ))}
        </ul>
      </Recolhivel>
    </div>
  );
}

/** Aba «Maiores devedores» do Aging no celular: cartões sem rolagem lateral mantendo `aging-ranking` e os links de ação. */
function AgingRankingCelular({ lado, bloco, podeVer }: { lado: "receber" | "pagar"; bloco: Bloco; podeVer: boolean }) {
  const rota = lado === "receber" ? "/financeiro/contas-a-receber" : "/financeiro/contas-a-pagar";
  const col = (id: string) => bloco.colunas.findIndex((c) => c.id === id);
  const visiveis = bloco.colunas.filter((c) => !/^f\d$/.test(c.id) && c.id !== "entidade_tipo");
  return (
    <>
    {lado === "receber" && podeVer && <p className="fin14-mudo rel-noprint">«Ver vencidos» abre os títulos vencidos do cliente. A cobrança de cada conta só é enviada após a sua confirmação.</p>}
    <table aria-label={bloco.titulo} className="rel16-tabela-cards" data-testid="aging-ranking">
      <thead>
        <tr>
          {visiveis.map((c) => <th key={c.id}>{c.titulo}</th>)}
        </tr>
      </thead>
      <tbody>
        {bloco.linhas.map((l, i) => {
          const id = l[col("acoes")];
          const nome = l[col("entidade")];
          const busca = { pessoa_id: id, pessoa_nome: nome, ...(l[col("entidade_tipo")] === "funcionario" ? { tipo: "funcionario" } : {}) };
          return (
            <tr key={i}>
              {visiveis.map((c) => {
                const v = l[col(c.id)];
                if (c.id === "acoes") {
                  return (
                    <td key={c.id} className="rel16-cel-acoes">
                      {id && podeVer ? (
                        <div className="rel16-acoes-wrap rel-noprint">
                          <Link to={rota} search={busca as never} className="btn" data-testid="aging-ver-titulos">Ver títulos</Link>
                          {lado === "receber" && (
                            <Link to={rota} search={{ ...busca, status: "atrasado" } as never} className="btn" data-testid="aging-cobrar">
                              Ver vencidos
                            </Link>
                          )}
                        </div>
                      ) : (
                        <span className="vazio">------</span>
                      )}
                    </td>
                  );
                }
                return (
                  <td key={c.id} data-label={c.titulo} className={c.id === "entidade" ? "rel16-cel-principal" : undefined}>
                    <span className={c.id === "entidade" ? undefined : "rel16-val"}>
                      {c.id === "total" ? brl(v) : c.id === "porcentagem" ? `${virgula(v)}%` : v}
                    </span>
                  </td>
                );
              })}
            </tr>
          );
        })}
      </tbody>
    </table>
    </>
  );
}

/** Alternativa textual explícita das faixas do Aging (complementa o gráfico de barras empilhadas). */
function AgingResumoTexto({ faixas }: { faixas: Bloco }) {
  return (
    <Recolhivel titulo="Resumo por faixa em texto" classe="rel16-alt">
      <ul className="rel16-texto-alt">
        {faixas.linhas.map((l, i) => (
          <li key={i}>
            <b>{i === 0 ? l[0] : `${l[0]} dias`}</b>: {brl(l[2])} ({virgula(l[3])}%, {l[1]} {Number(l[1]) === 1 ? "título" : "títulos"}).
          </li>
        ))}
      </ul>
    </Recolhivel>
  );
}

export default function RelatorioCelular({ info }: { info: RelatorioInfo }) {
  const nav = useNavigate();
  const s = useRelatorio(info);
  // erro-silencioso: só alimenta o botão de favorito; o relatório já veio do catálogo que a tela de fora conferiu
  const cat = useCatalogo();
  const { ehFavorito, alternarFavorito } = useRelatoriosFavoritos(cat.data ?? []);
  const [maisAberto, setMaisAberto] = useEstadoDaTela(`rel:${info.id}:cel:mais`, false);
  const [exportarAberto, setExportarAberto] = useEstadoDaTela(`rel:${info.id}:cel:exportar`, false);
  const [colunasAberto, setColunasAberto] = useEstadoDaTela(`rel:${info.id}:cel:colunas`, false);
  const [modoTabela, setModoTabela] = useEstadoDaTela<"cartoes" | "tabela">(`rel:${info.id}:cel:modo`, "cartoes");
  const idOrdenar = useId();
  const idPorPagina = useId();

  const r = s.r;
  const bloco = s.bloco;
  const extra = s.extra;
  const semRedePausada = s.gerado && !r && s.rel.isPaused && !s.rel.isError;
  const lojaSelecionada = s.filtros.loja_id === "todas"
    ? "Todas as lojas"
    : (s.me.data?.lojas ?? []).find((l) => l.id === s.filtros.loja_id)?.nome ?? s.me.data?.loja_atual?.nome;
  const subtitulo = s.temPeriodo
    ? [s.periodoAtual, lojaSelecionada].filter(Boolean).join(" · ")
    : lojaSelecionada;

  const podeImprimir = !!r && !((bloco?.linhas.length ?? 0) === 0 && r.grupos.length === 0 && r.cartoes.length === 0);
  const podeExportar = !s.baixando && !((!r || r.total === 0) && !ehProblema(s.rel.error, "aprovacao_necessaria"));
  const colunasGerenciaveis = info.colunas.filter((c) => !(info.id === "integridade-estoque" && INTEGRIDADE_OCULTAS.includes(c.id)));
  const favorito = ehFavorito(info.id);

  const acoesMais: AcaoDaFolha[] = [
    ...(info.id !== "contas-bancarias"
      ? [
          { rotulo: "Exportar planilha (.xlsx)", icone: FileXls, desabilitada: !podeExportar, aoTocar: () => void s.exportar("xlsx") },
          { rotulo: "Exportar CSV", icone: FileXls, desabilitada: !podeExportar, aoTocar: () => void s.exportar("csv") },
          { rotulo: "Imprimir / salvar PDF", icone: Printer, desabilitada: !podeImprimir, testid: "rel-imprimir", aoTocar: () => s.imprimir() },
          { rotulo: "Agendar envio", icone: CalendarCheck, aoTocar: () => s.setAgendando(true) },
          { rotulo: "Gerenciar colunas", icone: Columns, testid: "rel-colunas", aoTocar: () => setColunasAberto(true) },
          ...(r && r.grupos.length === 0
            ? [{ rotulo: modoTabela === "cartoes" ? "Ver como tabela rolável" : "Ver como cartões", icone: Table, aoTocar: () => setModoTabela(modoTabela === "cartoes" ? "tabela" : "cartoes") }]
            : []),
        ]
      : r?.impressao_controlada
        ? [{ rotulo: "Imprimir / salvar PDF", icone: Printer, desabilitada: !podeImprimir, testid: "rel-imprimir", aoTocar: () => s.imprimir() }]
        : []),
    ...(info.id === "estoque-parado" && s.can("marketing.promocoes.editar")
      ? [{ rotulo: "Fazer promoção", icone: Megaphone, testid: "rel-fazer-promocao", aoTocar: () => void nav({ to: "/marketing/promocoes" }) }]
      : []),
    { rotulo: favorito ? "Remover dos favoritos" : "Adicionar aos favoritos", icone: Star, aoTocar: () => alternarFavorito(info.id) },
  ];

  const campo = (f: RelatorioInfo["filtros"][number]) => {
    const v = s.rascunho[f.id] ?? "";
    const set = (x: string) => s.setRascunho({ ...s.rascunho, [f.id]: x });
    if (f.id === "loja_id") {
      return (
        <Select
          value={v}
          onChange={(e) => set(e.target.value)}
          placeholder={s.me.data?.loja_atual?.nome ?? "Loja atual"}
          options={[{ value: "todas", label: "Todas as lojas" }, ...(s.me.data?.lojas ?? []).map((l) => ({ value: l.id, label: l.nome }))]}
          aria-label={f.rotulo}
        />
      );
    }
    if (s.fontes.data && f.id in s.fontes.data.opcoes) {
      return <Select value={v} onChange={(e) => set(e.target.value)} placeholder="Todos" options={s.fontes.data.opcoes[f.id]} aria-label={f.rotulo} data-testid={`filtro-${f.id}`} />;
    }
    if (f.tipo === "escolha") {
      return <Select value={v} onChange={(e) => set(e.target.value)} placeholder="Todos" options={(f.opcoes ?? []).map((o) => ({ value: o.valor, label: o.rotulo }))} aria-label={f.rotulo} data-testid={`filtro-${f.id}`} />;
    }
    if (f.tipo === "vendedor" || f.id === "vendedor_id") {
      return <SelectBusca value={v} onChange={(e) => set(e.target.value)} placeholder="Todos" options={(s.vendedores.data?.items ?? []).map((x) => ({ value: x.id, label: x.nome }))} aria-label={f.rotulo} data-testid={`filtro-${f.id}`} />;
    }
    return <Input type={f.tipo === "data" ? "date" : "text"} value={v} onChange={(e) => set(e.target.value)} aria-label={f.rotulo} data-testid={`filtro-${f.id}`} />;
  };

  const renderTabela = (cols: RelatorioColuna[], linhas: string[][], tituloTabela: string, testid?: string, fotos?: string[], comIntegridade = false) => {
    const linhasVisiveis = linhas.filter(
      (l) => info.id !== "plano-de-contas" || ![...s.recolhidas].some((c) => l[cols.findIndex((x) => x.id === "classificacao")]?.startsWith(`${c}.`)),
    );
    const renderConteudo = (c: RelatorioColuna, l: string[], i: number, j: number) => {
      if (info.id === "plano-de-contas" && c.id === "plano" && cols.some((x) => x.id === "classificacao")) {
        const codigo = l[cols.findIndex((x) => x.id === "classificacao")];
        const ehGrupo = bloco?.grupos_recolhiveis?.includes(codigo);
        if (ehGrupo) {
          return (
            <button
              type="button"
              className="btn rel-arvore"
              style={{ minHeight: 44 }}
              aria-expanded={!s.recolhidas.has(codigo)}
              onClick={() =>
                s.setRecolhidas((old) => {
                  const next = new Set(old);
                  if (next.has(codigo)) next.delete(codigo);
                  else next.add(codigo);
                  return next;
                })
              }
            >
              {s.recolhidas.has(codigo) ? "▶" : "▼"} {l[j]}
            </button>
          );
        }
        return <span style={{ whiteSpace: "pre-wrap" }}>{l[j]}</span>;
      }
      if (bloco?.coluna_produto && c.id === bloco.coluna_produto) {
        return (
          <CelulaProduto foto={fotos?.[i] || null}>
            <Celula col={c} v={l[j]} />
          </CelulaProduto>
        );
      }
      return <Celula col={c} v={l[j]} vermelho={info.grupo === "financeiro"} />;
    };

    // o alto do cartão é o nome do registro, ainda que a primeira coluna seja outra (o tipo «PF», um código)
    const produto = cols.findIndex((c) => c.id === bloco?.coluna_produto);
    const principal = produto >= 0 ? produto : Math.max(0, cols.findIndex((c) => COLUNAS_DE_NOME.includes(c.id)));

    if (modoTabela === "tabela") {
      return (
        <div className="rel16-tabela-box">
          <table aria-label={tituloTabela} data-testid={testid}>
            <thead>
              <tr>
                {cols.map((c) => (
                  <th key={c.id} className={c.tipo === "dinheiro" || c.tipo === "numero" ? "r" : undefined}>{c.titulo}</th>
                ))}
                {comIntegridade && <th className="rel-noprint">Ação</th>}
              </tr>
            </thead>
            <tbody>
              {linhasVisiveis.map((l, i) => (
                <tr key={i}>
                  {cols.map((c, j) => (
                    <td key={c.id} className={c.tipo === "dinheiro" || c.tipo === "numero" ? "r num" : undefined}>
                      {renderConteudo(c, l, i, j)}
                    </td>
                  ))}
                  {comIntegridade && (
                    <td className="rel-noprint">
                      <GerarAjusteIntegridade a={s.acoesIntegridade[i]} lojaAtual={s.me.data?.loja_atual?.id} podeAjustar={s.can("estoque.ajustes.criar")} />
                    </td>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      );
    }

    return (
      <table aria-label={tituloTabela} className="rel16-tabela-cards" data-testid={testid}>
        <thead>
          <tr>
            {cols.map((c) => <th key={c.id}>{c.titulo}</th>)}
            {comIntegridade && <th className="rel-noprint">Ação</th>}
          </tr>
        </thead>
        <tbody>
          {linhasVisiveis.map((l, i) => (
            <tr key={i}>
              {cols.map((c, j) => (
                <td key={c.id} data-label={c.titulo} className={j === principal ? "rel16-cel-principal" : undefined}>
                  <span className={j === principal ? undefined : "rel16-val"}>{renderConteudo(c, l, i, j)}</span>
                </td>
              ))}
              {comIntegridade && (
                <td data-label="Ação" className="rel16-cel-acoes rel-noprint">
                  <GerarAjusteIntegridade a={s.acoesIntegridade[i]} lojaAtual={s.me.data?.loja_atual?.id} podeAjustar={s.can("estoque.ajustes.criar")} />
                </td>
              )}
            </tr>
          ))}
        </tbody>
      </table>
    );
  };

  const rodape =
    info.id === "contas-bancarias"
      ? r?.impressao_controlada
        ? <RodapeTarefa acao={{ rotulo: "Imprimir", icone: Printer, desabilitado: !podeImprimir, testid: "rel-imprimir", aoTocar: () => s.imprimir() }} />
        : undefined
      : (
        <RodapeTarefa
          secundaria={{ rotulo: "Agendar", icone: CalendarCheck, testid: "rel-agendar", aoTocar: () => s.setAgendando(true) }}
          acao={{ rotulo: "Exportar", icone: Export, desabilitado: !podeExportar, testid: "rel-exportar", aoTocar: () => setExportarAberto(true) }}
        />
      );

  const atalhoAtual = s.atalhos.find((a) => {
    const [de, ate] = a.faixa();
    return s.rascunho.de === de && s.rascunho.ate === ate;
  })?.rotulo ?? null;

  return (
    <div className="rel-raiz rel16-cel">
      {s.exportacaoNode}
      {s.marca(r?.impressao_controlada)}
      <div className="rel-print-cab">
        <b>{info.titulo}</b>
        {s.me.data?.loja_atual?.nome} · gerado em {fmtDataHoraSeg(new Date())}
        {s.aplicados.length > 0 && <div>Filtros: {s.aplicados.join(" · ")}</div>}
      </div>

      <Tela
        nome={`relatorio-${info.id}`}
        topo={
          <Topo
            titulo={info.titulo}
            subtitulo={subtitulo}
            aoTocarSubtitulo={info.filtros.length > 0 ? () => s.setAvancada(true) : undefined}
            aoVoltar={() => window.history.back()}
            acoes={[
              info.filtros.length > 0
                ? { rotulo: "Filtrar", icone: Funnel, selo: s.filtrosAtivos || undefined, abre: "dialog", testid: "rel-busca", aoTocar: () => s.setAvancada(true) }
                : undefined,
              { rotulo: "Mais ações", icone: DotsThreeVertical, abre: "dialog", testid: "rel-mais", aoTocar: () => setMaisAberto(true) },
            ]}
          />
        }
        rodape={rodape}
      >
        <div className="fin14-stack">
          {!s.gerado ? (
            <Empty
              icon={<Funnel className="ic" />}
              title="Selecione os filtros e toque em Gerar"
              text="Abra os filtros para selecionar os parâmetros deste relatório."
              action={<button type="button" className="btn primary" onClick={() => s.setAvancada(true)}>Abrir filtros</button>}
            />
          ) : semRedePausada ? (
            <EstadoSemConexao14b aoTentar={() => void s.rel.refetch()} />
          ) : s.rel.isError ? (
            <div role="alert">
              <Empty
                icon={<MagnifyingGlass className="ic" />}
                title="Não foi possível gerar o relatório"
                text={msgErroLeitura(s.rel.error, "Tente novamente.")}
                action={<button type="button" className="btn" onClick={() => void s.rel.refetch()}>Tentar novamente</button>}
              />
            </div>
          ) : s.rel.isLoading || !r || !bloco ? (
            <EsqueletoLista linhas={6} />
          ) : (
            <>
              {r.cartoes.length > 0 && (
                <div className="fin14-stack" data-testid="rel-cartoes">
                  {(() => {
                    const primeiro = r.cartoes[0];
                    const demais = r.cartoes.slice(1);
                    const negPrimeiro = primeiro.tipo === "dinheiro" ? negativoVermelho(primeiro.valor, info.grupo === "financeiro") : undefined;
                    return (
                      <>
                        <div className="fin14-cartao">
                          <div className="rel16-hero-anel">
                            <div>
                              <p className="fin14-cartao-titulo">{primeiro.rotulo}</p>
                              <p className={`fin14-hero-valor ${negPrimeiro ?? ""}`}>{valorCartao(primeiro)}</p>
                              {primeiro.detalhe && <p className="fin14-hero-sub">{primeiro.detalhe}</p>}
                            </div>
                            {primeiro.percentual && <AnelPorcento pct={Number(primeiro.percentual)} className="rel-anel" testid="rel-anel" />}
                          </div>
                        </div>
                        {demais.length > 0 && (
                          <div className="fin14-kpis">
                            {demais.map((c) => {
                              const neg = c.tipo === "dinheiro" ? negativoVermelho(c.valor, info.grupo === "financeiro") : undefined;
                              return (
                                <div key={c.rotulo} className="fin14-kpi">
                                  <div className="rel16-kpi-anel">
                                    <div>
                                      <span>{c.rotulo}</span>
                                      <strong className={neg}>{valorCartao(c)}</strong>
                                      {c.detalhe && <small>{c.detalhe}</small>}
                                    </div>
                                    {c.percentual && <AnelPorcento pct={Number(c.percentual)} className="rel-anel" testid="rel-anel" />}
                                  </div>
                                </div>
                              );
                            })}
                          </div>
                        )}
                      </>
                    );
                  })()}
                </div>
              )}

              {r.aviso && <p className="rel-aviso" role="status" data-testid="rel-aviso">{r.aviso}</p>}

              {r.pagamentos && r.pagamentos.length > 0 && (
                <div className="fin14-stack">
                  <p className="fin14-cartao-titulo">Formas de pagamento</p>
                  <div className="fin14-kpis">
                    {r.pagamentos.map((p, i) => (
                      <div key={i} className="fin14-kpi">
                        <span>{p.rotulo}</span>
                        <strong>{brl(p.valor)}</strong>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {r.impostos && r.impostos.length > 0 && (
                <div className="fin14-stack" data-testid="rel-impostos">
                  <p className="fin14-cartao-titulo">Impostos destacados nas notas</p>
                  <div className="fin14-kpis">
                    {r.impostos.map((p, i) => (
                      <div key={i} className="fin14-kpi">
                        <span>{p.rotulo}</span>
                        <strong>{brl(p.valor)}</strong>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {info.filtros.find((f) => f.id === "agrupar")?.opcoes?.some((o) => o.valor === "venda") && (
                <div className="rel16-barra-acoes rel-noprint">
                  <button
                    type="button"
                    className="btn"
                    onClick={() => s.agrupar(s.filtros.agrupar === "venda" ? "cliente" : "venda")}
                    data-testid="rel-agrupar"
                  >
                    {s.filtros.agrupar === "venda" ? <Rows className="ic" /> : <UsersThree className="ic" />}
                    {s.filtros.agrupar === "venda" ? "Por venda" : "Por cliente"}
                  </button>
                </div>
              )}

              {info.id.startsWith("aging-a-") && s.abas.length === 3 && (
                <>
                  <AgingGrafico lado={info.id === "aging-a-pagar" ? "pagar" : "receber"} faixas={s.abas[1]} ranking={s.abas[2]} />
                  <AgingResumoTexto faixas={s.abas[1]} />
                </>
              )}

              {s.abas.length > 1 && s.filtros.detalhado !== "nao" && (
                <div className="rel16-abas-wrap rel-noprint" data-testid="rel-abas">
                  <Tabs items={s.abas.map((b, i) => ({ value: String(i), label: b.titulo }))} value={String(s.aba)} onChange={(v) => s.setAba(Number(v))} />
                </div>
              )}

              {r.grafico && (
                <div className="rel16-abas-wrap rel-noprint" data-testid="rel-vistas">
                  <Tabs items={[{ value: "tabela", label: "Tabela" }, { value: "grafico", label: "Gráfico" }]} value={s.vista} onChange={(v) => s.setVista(v as "tabela" | "grafico")} />
                </div>
              )}

              {r.grafico && s.vista === "grafico" ? (
                <ParetoCelular g={r.grafico} />
              ) : info.id === "contas-bancarias" ? (
                <GraficoContasCelular linhas={bloco.linhas} total={r.total} pagina={s.page} porPagina={s.perPage} paginar={s.setPage} />
              ) : s.filtros.detalhado === "nao" ? null : extra && info.id.startsWith("aging-a-") && s.aba === 2 ? (
                <AgingRankingCelular
                  lado={info.id === "aging-a-pagar" ? "pagar" : "receber"}
                  bloco={extra}
                  podeVer={s.can(info.id === "aging-a-pagar" ? "financeiro.pagar.ver" : "financeiro.receber.ver")}
                />
              ) : extra ? (
                renderTabela(extra.colunas, extra.linhas, extra.titulo, "rel-tabela-extra")
              ) : r.total === 0 ? (
                <Empty
                  icon={<MagnifyingGlass className="ic" />}
                  title="Nenhum resultado para estes filtros"
                  text="Altere o período ou ajuste os filtros da busca avançada."
                  action={<button type="button" className="btn" onClick={s.limpar}>Limpar busca</button>}
                />
              ) : (
                <>
                  <div className="rel16-meta">
                    <span data-testid="rel-total">
                      {r.grupos.length > 0
                        ? r.total === 1 ? "1 grupo" : `${numeroAte(r.total, 3)} grupos`
                        : r.total === 1 ? "1 resultado" : `${numeroAte(r.total, 3)} resultados`}
                    </span>
                    {r.grupos.length > 0 && (
                      <button
                        type="button"
                        className="btn"
                        style={{ minHeight: 44 }}
                        onClick={() => s.setAbertos(s.abertos.size === r.grupos.length ? new Set() : new Set(r.grupos.map((_, i) => i)))}
                        data-testid="rel-expandir"
                      >
                        {s.abertos.size === r.grupos.length ? "Recolher tudo" : "Expandir tudo"}
                      </button>
                    )}
                  </div>

                  {r.grupos.length === 0 && s.colunasEscolhidas.some((c) => c.ordenavel) && (
                    <div className="rel16-ordenar-linha rel-noprint">
                      <label htmlFor={idOrdenar} className="sr-only">Ordenar por</label>
                      <select
                        id={idOrdenar}
                        value={s.sort.campo}
                        onChange={(e) => { s.setSort({ campo: e.target.value, ordem: "asc" }); s.setPage(1); }}
                        aria-label="Ordenar por"
                        data-testid="rel-ordenar"
                      >
                        {s.colunasEscolhidas.filter((c) => c.ordenavel).map((c) => (
                          <option key={c.id} value={c.id}>{c.titulo}</option>
                        ))}
                      </select>
                      <button
                        type="button"
                        className="btn"
                        onClick={() => s.setSort((x) => ({ ...x, ordem: x.ordem === "asc" ? "desc" : "asc" }))}
                        aria-label={s.sort.ordem === "asc" ? "Ordem crescente" : "Ordem decrescente"}
                      >
                        {s.sort.ordem === "asc" ? <CaretUp className="ic" /> : <CaretDown className="ic" />}
                      </button>
                    </div>
                  )}

                  {r.grupos.length > 0 ? (
                    <div className="rel16-grupos" data-testid="rel-grupos">
                      {r.grupos.map((g, i) => (
                        <details
                          key={`${g.titulo}-${i}`}
                          className="rel16-grupo"
                          open={s.abertos.has(i)}
                          onToggle={(e) => {
                            const aberto = (e.currentTarget as HTMLDetailsElement).open;
                            s.setAbertos((a) => {
                              if (a.has(i) === aberto) return a;
                              const n = new Set(a);
                              if (aberto) n.add(i);
                              else n.delete(i);
                              return n;
                            });
                          }}
                          data-testid="rel-grupo"
                        >
                          <summary>
                            <b>{g.titulo}</b>
                            {g.subtitulo && <small>{g.subtitulo}</small>}
                            <small>{g.itens} {g.itens === 1 ? "item" : "itens"} · {g.quantidade} un · {brl(g.total)}</small>
                          </summary>
                          <div className="rel16-grupo-corpo">
                            {renderTabela(s.colunasEscolhidas, g.linhas, `${info.titulo}: ${g.titulo}`, undefined, g.fotos)}
                          </div>
                        </details>
                      ))}
                    </div>
                  ) : (
                    renderTabela(s.colunasEscolhidas, bloco.linhas, info.titulo, "rel-tabela", bloco.fotos, info.id === "integridade-estoque")
                  )}

                  <div className="rel16-pager rel-noprint">
                    <div className="rel16-ordenar-linha">
                      <label htmlFor={idPorPagina}>Por página</label>
                      <select
                        id={idPorPagina}
                        value={s.perPage}
                        onChange={(e) => { s.setPerPage(Number(e.target.value)); s.setPage(1); }}
                        aria-label="Por página"
                        data-testid="rel-por-pagina"
                      >
                        {[25, 50, 100, 500].map((n) => <option key={n} value={n}>{n}</option>)}
                      </select>
                    </div>
                    <span>Página {s.page} de {s.paginas}</span>
                    <div className="btns">
                      <BotoesPagina pagina={s.page} total={r.total} tamanho={s.perPage} paginar={s.setPage} rotulos={["Página anterior", "Próxima página"]} />
                    </div>
                  </div>
                </>
              )}
            </>
          )}
        </div>
      </Tela>

      <Folha
        aberta={s.avancada}
        titulo="Filtrar relatório"
        testid="rel-busca-painel"
        onFechar={() => s.setAvancada(false)}
        rodape={
          <>
            <Button type="button" className="cel-bt alto" data-testid="rel-limpar" onClick={() => { s.limpar(); s.setAvancada(false); }}>
              Limpar
            </Button>
            <Button type="button" className="cel-bt primary alto" data-testid="rel-gerar" onClick={() => { s.gerar(); s.setAvancada(false); }}>
              Gerar relatório
            </Button>
          </>
        }
      >
        {/* Enter num campo gera o relatório, como no computador. Sem `<form>`: os botões dos campos enviariam junto */}
        <div
          className="rel16-folha-stack"
          onKeyDown={(e) => {
            const campo = e.target as HTMLElement;
            if (e.key !== "Enter" || e.defaultPrevented || !(campo instanceof HTMLInputElement) || campo.type === "checkbox") return;
            if (!e.currentTarget.contains(campo) || campo.hasAttribute("data-lista-aberta")) return;
            e.preventDefault();
            s.gerar();
            s.setAvancada(false);
          }}
        >
          {s.temPeriodo && (
            <div className="fin14-grupo">
              <span className="fin14-rotulo" aria-hidden="true">Atalhos de período</span>
              <Pilulas
                rotulo="Atalhos de período"
                valor={atalhoAtual}
                aoEscolher={(rotulo) => {
                  const a = s.atalhos.find((x) => x.rotulo === rotulo);
                  if (!a) return;
                  const [de, ate] = a.faixa();
                  s.setRascunho({ ...s.rascunho, de, ate });
                }}
                opcoes={s.atalhos.map((a) => ({ valor: a.rotulo, rotulo: a.rotulo }))}
              />
            </div>
          )}
          {info.filtros.map((f) => (
            <Field key={f.id} label={f.rotulo}>
              {campo(f)}
            </Field>
          ))}
          <ErroOpcoes q={s.vendedores} oque="os vendedores" />
          <ErroOpcoes q={s.opcoesDasFontes} oque="as opções dos filtros" />
        </div>
      </Folha>

      <FolhaDeAcoes
        aberta={exportarAberto}
        titulo="Exportar ou imprimir"
        onFechar={() => setExportarAberto(false)}
        acoes={[
          { rotulo: "Planilha (.xlsx)", icone: FileXls, testid: "rel-exportar-xlsx", desabilitada: !podeExportar, aoTocar: () => void s.exportar("xlsx") },
          { rotulo: "CSV", icone: FileXls, testid: "rel-exportar-csv", desabilitada: !podeExportar, aoTocar: () => void s.exportar("csv") },
          { rotulo: "Imprimir / salvar PDF", icone: Printer, desabilitada: !podeImprimir, aoTocar: () => s.imprimir() },
        ]}
      />

      <Folha aberta={colunasAberto} titulo="Gerenciar colunas" testid="rel-colunas-painel" onFechar={() => setColunasAberto(false)}>
        <div className="rel16-folha-stack">
          <p className="fin14-mudo">Selecione o que aparece na tela, na impressão e no arquivo.</p>
          <div className="rel16-col-lista">
            {colunasGerenciaveis.map((c) => (
              <label key={c.id} className="rel16-col-item">
                <input
                  type="checkbox"
                  checked={s.colunas.includes(c.id)}
                  onChange={() => s.alternar(c.id)}
                  data-testid={`coluna-${c.id}`}
                />
                <span className="rel16-col-nome">{c.titulo}</span>
              </label>
            ))}
          </div>
        </div>
      </Folha>

      <FolhaDeAcoes aberta={maisAberto} onFechar={() => setMaisAberto(false)} acoes={acoesMais} />

      <AgendarEnvio
        aberto={s.agendando}
        onFechar={() => s.setAgendando(false)}
        nomeSugerido={info.titulo}
        origem={{
          tipo: "relatorio",
          relatorioId: info.id,
          filtros: Object.fromEntries(Object.entries(s.filtros).filter(([, v]) => v)),
          colunas: s.colunas,
          sort: s.sort.campo,
          ordem: s.sort.ordem,
          temPeriodo: s.temPeriodo,
        }}
      />
    </div>
  );
}
