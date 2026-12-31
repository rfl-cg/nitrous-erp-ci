// Custo em alta e Custo defasado no celular (CEL-16A): cartões com foto (CelulaProduto), seleção em lote e folha de reavaliação.
import { ehProblema } from "@nitrous/api-client";
import {
  ArrowsDownUp,
  DotsThreeVertical,
  FileXls,
  Funnel,
  MagnifyingGlass,
  Printer,
} from "@phosphor-icons/react";
import { msgErroLeitura } from "../../../lib/erro";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, inteiroDoTexto } from "../../../lib/format";
import { OQUE } from "../../../lib/nomes-apoio";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, TopoSelecao } from "../../../ui/celular/Topo";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { CelulaProduto } from "../../../ui/LinhaProduto";
import { CarregarMais } from "../../../ui/ListaCartoes";
import { Button, Empty, Field, Input, InputInteiro, Select, Textarea } from "../../../ui/ui";
import { EstadoSemConexao14b } from "../../financeiro/celular/comum-14b";
import "../../estoque/custo-loja.css";
import {
  chaveCusto,
  diaCusto,
  numCusto,
  SELO_CUSTO,
  useCustosCompras,
  type AcaoCusto,
  type ModoCusto,
} from "../custosComprasRegras";
import "./relatorios-celular.css";

function AtualizarCustoFolha({ s, alvo }: { s: ReturnType<typeof useCustosCompras>; alvo: AcaoCusto[] }) {
  const { motivo, setMotivo, tentou, salvando, fotos } = s;
  const onClose = () => s.setAlvo(null);
  const titulo = alvo.length === 1 ? "Atualizar custo" : `Atualizar custo de ${alvo.length} produtos`;

  return (
    <Folha
      aberta
      titulo={titulo}
      onFechar={onClose}
      rodape={
        <>
          <Button type="button" className="cel-bt alto" onClick={onClose}>
            Cancelar
          </Button>
          <Button type="button" className="cel-bt primary alto" carregando={salvando} onClick={() => void s.confirmarAtualizacao()} data-testid="custos-confirmar">
            Atualizar
          </Button>
        </>
      }
    >
      <div className="custo-dialogo">
        <p className="custo-aviso">
          O custo médio de cada produto na loja passa a ser o da última compra, a partir de agora. As vendas já realizadas mantêm o custo anterior. A alteração é registrada no histórico de custos.
        </p>
        <ul className="rel-custos-lista">
          {alvo.map((a) => (
            <li key={chaveCusto(a)}>
              <CelulaProduto foto={fotos.get(a.item_id)}>
                <strong>{a.produto}</strong>
                <small>{a.loja}</small>
              </CelulaProduto>
              <span className="num">{brl(a.custo_atual)} → {brl(a.custo_sugerido)}</span>
            </li>
          ))}
        </ul>
        <Field label="Motivo" req error={tentou && !motivo.trim() ? "Informe o motivo." : undefined}>
          <Textarea value={motivo} onChange={(e) => setMotivo(e.target.value)} maxLength={300} rows={2} aria-label="Motivo da atualização" />
        </Field>
      </div>
    </Folha>
  );
}

export default function CustosComprasCelular({ modo }: { modo: ModoCusto }) {
  const s = useCustosCompras(modo);
  const [filtrosAbertos, setFiltrosAbertos] = useEstadoDaTela(`rel:custos:${modo}:cel:filtros`, false);
  const [maisAberto, setMaisAberto] = useEstadoDaTela(`rel:custos:${modo}:cel:mais`, false);
  const [ordenarAberto, setOrdenarAberto] = useEstadoDaTela(`rel:custos:${modo}:cel:ordenar`, false);

  const nomeLoja = s.filtros.loja_id === "todas"
    ? "Todas as lojas"
    : (s.lojas.data ?? []).find((l) => l.id === s.filtros.loja_id)?.nome ?? "Loja";
  const limiarTexto = modo === "subiu" ? `Alta mínima ${s.filtros[s.cfg.filtro]}%` : `${s.filtros[s.cfg.filtro]} dias sem atualização`;
  const subtitulo = `${limiarTexto} · ${nomeLoja}`;
  const filtrosAtivos =
    (s.filtros.loja_id !== "todas" ? 1 : 0) +
    (s.filtros[s.cfg.filtro] !== s.cfg.padrao ? 1 : 0);

  const semRedePausada = !s.r && s.resultado.isPaused && !s.resultado.isError;
  const podeExportar = !s.baixando && !(!s.r?.total && !ehProblema(s.resultado.error, "aprovacao_necessaria"));

  const opcoesOrdem = [
    { id: "produto", label: "Produto" },
    { id: "situacao", label: "Situação" },
    { id: "custo_registrado", label: "Custo registrado" },
    { id: "custo_compra", label: "Última compra" },
    modo === "subiu" ? { id: "impacto_orcamentos", label: "Orçamentos abertos" } : { id: "dias", label: "Sem atualização" },
  ];

  const acoesMais: AcaoDaFolha[] = [
    { rotulo: "Exportar planilha (.xlsx)", icone: FileXls, desabilitada: !podeExportar, aoTocar: () => void s.exportar("xlsx") },
    { rotulo: "Exportar CSV", icone: FileXls, desabilitada: !podeExportar, aoTocar: () => void s.exportar("csv") },
    ...(s.r?.impressao_controlada
      ? [{ rotulo: "Imprimir / salvar PDF", icone: Printer, desabilitada: !s.r.total, aoTocar: s.sair }]
      : []),
    { rotulo: "Ordenar lista", icone: ArrowsDownUp, aoTocar: () => setOrdenarAberto(true) },
  ];

  const topo = s.marcados.size > 0 && s.podeAtualizar ? (
    <TopoSelecao
      titulo={s.marcados.size === 1 ? "1 produto selecionado" : `${s.marcados.size} produtos selecionados`}
      aoFechar={() => s.setMarcados(new Map())}
      aoSelecionarTodos={() => s.setMarcados(s.todos ? new Map() : new Map(s.atualizaveis.map((a) => [chaveCusto(a), a])))}
      rotuloTodos={s.todos ? "Desmarcar todos" : "Selecionar todos"}
    />
  ) : (
    <Topo
      titulo={s.cfg.titulo}
      subtitulo={subtitulo}
      aoTocarSubtitulo={() => setFiltrosAbertos(true)}
      aoVoltar={() => window.history.back()}
      acoes={[
        { rotulo: "Filtrar", icone: Funnel, selo: filtrosAtivos || undefined, abre: "dialog", testid: "rel-busca", aoTocar: () => setFiltrosAbertos(true) },
        { rotulo: "Mais ações", icone: DotsThreeVertical, abre: "dialog", aoTocar: () => setMaisAberto(true) },
      ]}
    />
  );

  const rodape =
    s.marcados.size > 0 && s.podeAtualizar ? (
      <RodapeTarefa
        acao={{
          rotulo: `Atualizar custo (${s.marcados.size})`,
          testid: "custos-atualizar-lote",
          aoTocar: () => s.abrirAtualizacao([...s.marcados.values()]),
        }}
      />
    ) : s.r?.impressao_controlada ? (
      <RodapeTarefa
        acao={{
          rotulo: "Imprimir",
          icone: Printer,
          desabilitado: !s.r.total,
          testid: "rel-imprimir",
          aoTocar: s.sair,
        }}
      />
    ) : undefined;

  return (
    <div className="rel-raiz rel16-cel">
      {s.exportacaoNode}
      {s.marca(s.r?.impressao_controlada)}

      <Tela nome={`relatorio-${s.cfg.id}`} topo={topo} rodape={rodape}>
        <div className="fin14-stack">
          <ErroApoio consultas={[[s.lojas, OQUE.lojas]]} />

          {semRedePausada ? (
            <EstadoSemConexao14b aoTentar={() => void s.resultado.refetch()} />
          ) : s.resultado.isLoading ? (
            <EsqueletoLista linhas={6} />
          ) : s.resultado.isError ? (
            <Empty
              icon={<MagnifyingGlass className="ic" />}
              title="Não foi possível carregar o relatório"
              text={msgErroLeitura(s.resultado.error, "Tente novamente.")}
              action={<button type="button" className="btn" onClick={() => void s.resultado.refetch()}>Tentar novamente</button>}
            />
          ) : s.r && (s.r.total === 0 ? (
            <Empty icon={<MagnifyingGlass className="ic" />} title="Nada a corrigir" text={s.cfg.vazio} />
          ) : (
            <>
              {s.r.cartoes.length > 0 && (
                <div className="fin14-stack" data-testid="rel-cartoes">
                  <div className="fin14-cartao">
                    <p className="fin14-cartao-titulo">{s.r.cartoes[0].rotulo}</p>
                    <p className="fin14-hero-valor">
                      {s.r.cartoes[0].tipo === "dinheiro" ? brl(s.r.cartoes[0].valor) : s.r.cartoes[0].valor}
                    </p>
                    {s.r.cartoes[0].detalhe && <p className="fin14-hero-sub">{s.r.cartoes[0].detalhe}</p>}
                  </div>
                  {s.r.cartoes.length > 1 && (
                    <div className="fin14-kpis">
                      {s.r.cartoes.slice(1).map((c) => (
                        <div key={c.rotulo} className="fin14-kpi">
                          <span>{c.rotulo}</span>
                          <strong>{c.tipo === "dinheiro" ? brl(c.valor) : c.valor}</strong>
                          {c.detalhe && <small>{c.detalhe}</small>}
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              )}

              <div className="rel16-meta">
                <span>Mostrando {s.mostrados} de {s.r.total}</span>
              </div>

              <table aria-label={s.cfg.titulo} className="rel16-tabela-cards" data-testid="rel-tabela">
                <thead>
                  <tr>
                    <th>Produto</th>
                    <th>Situação</th>
                    <th>Custo registrado</th>
                    <th>Última compra</th>
                    <th>{modo === "subiu" ? "Orçamentos abertos" : "Sem atualização"}</th>
                    {modo === "subiu" && <th>Tabelas de preço</th>}
                    {s.podeAtualizar && <th>Ações</th>}
                  </tr>
                </thead>
                <tbody>
                  {s.linhas.map(({ v, acao, foto }, i) => (
                    <tr key={acao ? chaveCusto(acao) : i}>
                      <td data-label="Produto" className="rel16-cel-principal">
                        <div className="rel16-custo-cab">
                          {s.podeAtualizar && acao?.pode_atualizar && (
                            <label className="rel16-custo-check-alvo">
                              <input
                                type="checkbox"
                                aria-label={`Marcar ${v("produto")}`}
                                checked={s.marcados.has(chaveCusto(acao))}
                                onChange={() => s.alternar(acao)}
                              />
                            </label>
                          )}
                          <div className="rel16-custo-prod">
                            <CelulaProduto foto={foto}>
                              <strong>{v("produto")}</strong>
                              <small>{v("codigo")} · {v("loja")}</small>
                            </CelulaProduto>
                          </div>
                        </div>
                      </td>
                      <td data-label="Situação">
                        <span className="rel16-val">
                          <span className={`status ${SELO_CUSTO[v("situacao")] ?? "s-draft"}`}>{v("situacao")}</span>
                        </span>
                      </td>
                      <td data-label="Custo registrado">
                        <span className="rel16-val">{brl(v("custo_registrado"))}</span>
                      </td>
                      <td data-label="Última compra">
                        <span className="rel16-val">
                          {v("custo_compra") ? (
                            <>
                              {brl(v("custo_compra"))}
                              {v("alta_pct") && (
                                <small>{Number(v("alta_pct")) > 0 ? "+" : ""}{numCusto(v("alta_pct"))}% · {diaCusto(v("ultima_compra"))} · compra nº {v("compra")}</small>
                              )}
                            </>
                          ) : (
                            <small>Sem compra</small>
                          )}
                        </span>
                      </td>
                      {modo === "subiu" ? (
                        <td data-label="Orçamentos abertos">
                          <span className="rel16-val">
                            {Number(v("orcamentos")) > 0 ? (
                              <>
                                {v("orcamentos")} · +{brl(v("impacto_orcamentos"))}
                                <small>margem {numCusto(v("margem_orcamentos"), 1)}% para {numCusto(v("margem_orcamentos_nova"), 1)}%</small>
                              </>
                            ) : (
                              <small>Nenhum</small>
                            )}
                          </span>
                        </td>
                      ) : (
                        <td data-label="Sem atualização">
                          <span className="rel16-val">
                            {v("situacao") === "Sem custo" ? <small>Custo zerado</small> : <>{v("dias")} dias<small>houve compra depois</small></>}
                          </span>
                        </td>
                      )}
                      {modo === "subiu" && (
                        <td data-label="Tabelas de preço">
                          <span className="rel16-val">
                            {v("margem_tabela_nova") ? (
                              <>
                                {Number(v("tabelas_abaixo")) > 0 ? `${v("tabelas_abaixo")} abaixo do custo` : "Acima do custo"}
                                <small>pior margem {numCusto(v("margem_tabela_nova"), 1)}%</small>
                              </>
                            ) : (
                              <small>Sem tabela</small>
                            )}
                          </span>
                        </td>
                      )}
                      {s.podeAtualizar && acao?.pode_atualizar && (
                        <td data-label="Ações" className="rel16-cel-acoes">
                          <div className="rel16-acoes-wrap rel-noprint">
                            <button type="button" className="btn" onClick={() => s.abrirAtualizacao([acao])} data-testid="custos-atualizar">
                              Atualizar custo
                            </button>
                          </div>
                        </td>
                      )}
                    </tr>
                  ))}
                </tbody>
              </table>

              <CarregarMais lista={s.resultado} carregados={s.mostrados} />
            </>
          ))}
        </div>
      </Tela>

      <Folha
        aberta={filtrosAbertos}
        titulo={`Filtrar ${s.cfg.titulo.toLowerCase()}`}
        onFechar={() => setFiltrosAbertos(false)}
        rodape={
          <>
            <Button
              type="button"
              className="cel-bt alto"
              onClick={() => {
                const p = { loja_id: "todas", [s.cfg.filtro]: s.cfg.padrao };
                s.setRascunho(p);
                s.aplicar(p);
                setFiltrosAbertos(false);
              }}
            >
              Limpar
            </Button>
            <Button
              type="button"
              className="cel-bt primary alto"
              onClick={() => {
                s.aplicar();
                setFiltrosAbertos(false);
              }}
            >
              Gerar relatório
            </Button>
          </>
        }
      >
        <div className="rel16-folha-stack">
          <Field label="Loja">
            <Select
              value={s.rascunho.loja_id}
              onChange={(e) => s.setRascunho((f) => ({ ...f, loja_id: e.target.value }))}
              options={[{ value: "todas", label: "Todas as lojas" }, ...(s.lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))]}
            />
          </Field>
          <Field label={s.cfg.rotulo}>
            {s.cfg.filtro === "dias_defasado" ? (
              <InputInteiro
                min={0}
                required
                value={inteiroDoTexto(s.rascunho[s.cfg.filtro] ?? "")}
                onChange={(n) => s.setRascunho((f) => ({ ...f, [s.cfg.filtro]: n === null ? "" : String(n) }))}
                aria-label={s.cfg.rotulo}
                data-testid="custos-filtro"
              />
            ) : (
              <Input
                kind="decimal"
                required
                value={s.rascunho[s.cfg.filtro] ?? ""}
                onChange={(e) => s.setRascunho((f) => ({ ...f, [s.cfg.filtro]: e.target.value }))}
                aria-label={s.cfg.rotulo}
                data-testid="custos-filtro"
              />
            )}
          </Field>
        </div>
      </Folha>

      <Folha aberta={ordenarAberto} titulo="Ordenar lista" onFechar={() => setOrdenarAberto(false)}>
        <ul className="cel-acoes">
          {opcoesOrdem.map((c) => (
            <li key={c.id}>
              <button
                type="button"
                onClick={() => {
                  s.ordenar(c.id);
                  setOrdenarAberto(false);
                }}
              >
                <span>
                  {c.label}
                  {s.ordem.campo === c.id && <small>{s.ordem.ordem === "desc" ? "Maior para menor" : "Menor para maior"}</small>}
                </span>
              </button>
            </li>
          ))}
        </ul>
      </Folha>

      <FolhaDeAcoes aberta={maisAberto} onFechar={() => setMaisAberto(false)} acoes={acoesMais} />

      {s.alvo && <AtualizarCustoFolha s={s} alvo={s.alvo} />}
    </div>
  );
}
