// Clientes inativos no celular (CEL-16A): destaque de receita não realizada, faixas rápidas, cartões e folha de filtros.
import { ehProblema } from "@nitrous/api-client";
import {
  ArrowUpRight,
  ArrowsDownUp,
  DotsThreeVertical,
  Export,
  FileXls,
  Funnel,
  MagnifyingGlass,
  PaperPlaneTilt,
  Printer,
  WhatsappLogo,
} from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { fmtDiaISO as data } from "../../../lib/datas";
import { msgErroLeitura } from "../../../lib/erro";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, inteiroDoTexto } from "../../../lib/format";
import { OQUE } from "../../../lib/nomes-apoio";
import { linkWhatsApp, temWhatsApp } from "../../../lib/whatsapp";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { CarregarMais } from "../../../ui/ListaCartoes";
import { SelectBusca } from "../../../ui/SelectBusca";
import { Button, Empty, Field, InputInteiro, Select } from "../../../ui/ui";
import { EstadoSemConexao14b } from "../../financeiro/celular/comum-14b";
import {
  COLUNAS_INATIVOS,
  decimalInativos,
  FAIXAS_INATIVOS,
  MENSAGEM_WHATSAPP_INATIVOS,
  totalClientes,
  useClientesInativos,
} from "../clientesInativosRegras";
import "./relatorios-celular.css";

export default function ClientesInativosCelular() {
  const s = useClientesInativos();
  const [filtrosAbertos, setFiltrosAbertos] = useEstadoDaTela("rel:inativos:cel:filtros", false);
  const [maisAberto, setMaisAberto] = useEstadoDaTela("rel:inativos:cel:mais", false);
  const [exportarAberto, setExportarAberto] = useEstadoDaTela("rel:inativos:cel:exportar", false);
  const [ordenarAberto, setOrdenarAberto] = useEstadoDaTela("rel:inativos:cel:ordenar", false);

  const nomeLoja = s.filtros.loja_id === "todas"
    ? "Todas as lojas"
    : (s.lojas.data ?? []).find((l) => l.id === s.filtros.loja_id)?.nome ?? "Loja";
  const subtitulo = `Sem compras há ${s.filtros.dias_inativo} dias · ${nomeLoja}`;
  const filtrosAtivos =
    (s.filtros.loja_id !== "todas" ? 1 : 0) +
    (s.filtros.vendedor_id ? 1 : 0) +
    (s.filtros.minimo_compras !== "2" ? 1 : 0);

  const semRedePausada = !s.r && s.resultado.isPaused && !s.resultado.isError;
  const podeExportar = !s.baixando && !(!s.r?.total && !ehProblema(s.resultado.error, "aprovacao_necessaria"));

  const acoesMais: AcaoDaFolha[] = [
    { rotulo: "Exportar planilha (.xlsx)", icone: FileXls, desabilitada: !podeExportar, aoTocar: () => void s.exportar("xlsx") },
    { rotulo: "Exportar CSV", icone: FileXls, desabilitada: !podeExportar, aoTocar: () => void s.exportar("csv") },
    ...(s.podeImp
      ? [
          {
            rotulo: "PDF / Imprimir",
            icone: Printer,
            desabilitada: !s.r?.total,
            aoTocar: () => {
              if (s.mostrados < (s.r?.total ?? 0)) s.toast(`Imprimindo os ${s.mostrados} clientes carregados.`);
              s.imprimir();
            },
          },
        ]
      : []),
    { rotulo: "Enviar ao vendedor", icone: PaperPlaneTilt, desabilitada: !s.r?.total || s.baixando, aoTocar: () => void s.enviarLista() },
    { rotulo: "Ordenar lista", icone: ArrowsDownUp, aoTocar: () => setOrdenarAberto(true) },
  ];

  const faixaValor = FAIXAS_INATIVOS.includes(s.filtros.dias_inativo as (typeof FAIXAS_INATIVOS)[number]) && !s.personalizado
    ? s.filtros.dias_inativo
    : "personalizado";

  return (
    <div className="rel-raiz rel16-cel">
      {s.exportacaoNode}
      {s.marca(s.r?.impressao_controlada)}

      <Tela
        nome="relatorio-clientes-inativos"
        topo={
          <Topo
            titulo="Clientes inativos"
            subtitulo={subtitulo}
            aoTocarSubtitulo={() => setFiltrosAbertos(true)}
            aoVoltar={() => window.history.back()}
            acoes={[
              { rotulo: "Filtrar", icone: Funnel, selo: filtrosAtivos || undefined, abre: "dialog", aoTocar: () => setFiltrosAbertos(true) },
              { rotulo: "Mais ações", icone: DotsThreeVertical, abre: "dialog", aoTocar: () => setMaisAberto(true) },
            ]}
          />
        }
        rodape={
          <RodapeTarefa
            secundaria={{ rotulo: "Enviar", icone: PaperPlaneTilt, aoTocar: () => void s.enviarLista() }}
            acao={{ rotulo: "Exportar", icone: Export, desabilitado: !podeExportar, aoTocar: () => setExportarAberto(true) }}
          />
        }
      >
        <div className="fin14-stack">
          <ErroApoio consultas={[[s.lojas, OQUE.lojas], [s.vendedores, OQUE.vendedores]]} />

          <Pilulas
            rotulo="Sem compras há"
            valor={faixaValor}
            aoEscolher={(v) => {
              if (v === "personalizado") {
                s.setPersonalizado(true);
                setFiltrosAbertos(true);
                return;
              }
              s.setPersonalizado(false);
              const novo = { ...s.filtros, dias_inativo: v };
              s.setRascunho(novo);
              s.aplicar(novo);
            }}
            opcoes={[
              ...FAIXAS_INATIVOS.map((d) => ({ valor: d, rotulo: `${d} dias` })),
              { valor: "personalizado", rotulo: "Personalizado" },
            ]}
          />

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
          ) : s.r && s.resumo && (s.r.total === 0 ? (
            <Empty
              icon={<MagnifyingGlass className="ic" />}
              title="Nenhum cliente inativo"
              text={`Nenhum cliente com ${s.resumo.minimo} ou mais compras passou ao menos ${s.resumo.dias} dias sem comprar neste filtro.`}
              action={
                <button
                  type="button"
                  className="btn"
                  onClick={() => {
                    const f = { ...s.filtros, dias_inativo: "30" };
                    s.setRascunho(f);
                    s.setPersonalizado(false);
                    s.aplicar(f);
                  }}
                >
                  Exibir com 30 dias
                </button>
              }
            />
          ) : (
            <>
              <div className="fin14-stack" data-testid="rel-cartoes">
                <div className="fin14-cartao">
                  <p className="fin14-cartao-titulo">Receita não realizada</p>
                  <p className="fin14-hero-valor">{brl(s.resumo.perdido)}</p>
                  <p className="fin14-hero-sub">Estimativa: compras esperadas multiplicadas pelo ticket médio</p>
                </div>
                <div className="fin14-kpis">
                  <div className="fin14-kpi">
                    <span>Clientes inativos</span>
                    <strong>{s.r.total}</strong>
                    <small>de {s.resumo.base} ({s.resumo.minimo}+ compras em {s.resumo.meses} meses)</small>
                  </div>
                  <div className="fin14-kpi">
                    <span>Taxa de churn</span>
                    <strong>{decimalInativos(s.resumo.taxa)}%</strong>
                    {s.resumo.variacao_pp && (
                      <small>{Number(s.resumo.variacao_pp) > 0 ? "+" : ""}{decimalInativos(s.resumo.variacao_pp)} p.p. contra {s.resumo.dias} dias anteriores</small>
                    )}
                  </div>
                </div>
              </div>

              <div className="rel16-meta">
                <span>
                  {totalClientes(s.r.total)} · Ticket médio {brl(s.resumo.ticket)}
                </span>
                <span>Mostrando {s.mostrados} de {s.r.total}</span>
              </div>

              <table aria-label="Clientes inativos" className="rel16-tabela-cards" data-testid="rel-tabela">
                <thead>
                  <tr>
                    {COLUNAS_INATIVOS.map((c) => <th key={c.id}>{c.label}</th>)}
                  </tr>
                </thead>
                <tbody>
                  {s.paginadas.flatMap((p) => {
                    const bloco = p.blocos[0];
                    if (!bloco) return [];
                    const indices = new Map(bloco.colunas.map((c, i) => [c.id, i]));
                    return bloco.linhas.map((linha, i) => {
                      const v = (id: string) => linha[indices.get(id) ?? -1] ?? "";
                      const acao = p.acoes_inativos?.[i];
                      return (
                        <tr key={acao?.cliente_id ?? i}>
                          <td data-label="Cliente" className="rel16-cel-principal">
                            <strong>{v("cliente")}</strong>
                            {(v("loja") || v("vendedor")) && <small>{[v("loja"), v("vendedor")].filter(Boolean).join(" · ")}</small>}
                          </td>
                          <td data-label="Última compra">
                            <span className="rel16-val">
                              {data(v("ultima_compra"))}
                              <small>há {v("dias")} dias</small>
                            </span>
                          </td>
                          <td data-label="Ticket médio">
                            <span className="rel16-val">{brl(v("ticket"))}</span>
                          </td>
                          <td data-label="Frequência anterior">
                            <span className="rel16-val">
                              {v("intervalo") ? `A cada ${decimalInativos(v("intervalo"))} dias` : "—"}
                              <small>{v("compras")} compras</small>
                            </span>
                          </td>
                          <td data-label="Receita não realizada">
                            <strong className="rel16-val">{brl(v("perdido"))}</strong>
                          </td>
                          <td data-label="Ações" className="rel16-cel-acoes">
                            <div className="rel16-acoes-wrap rel-noprint">
                              {acao && (
                                <Link className="btn" to="/cadastros/clientes/$id" params={{ id: acao.cliente_id }}>
                                  <ArrowUpRight className="ic" />
                                  Abrir cliente
                                </Link>
                              )}
                              {acao && temWhatsApp(acao.celular) ? (
                                <a className="btn" href={linkWhatsApp(acao.celular, MENSAGEM_WHATSAPP_INATIVOS)} target="_blank" rel="noopener noreferrer">
                                  <WhatsappLogo className="ic" />
                                  WhatsApp
                                </a>
                              ) : (
                                <button className="btn" type="button" disabled>Sem celular</button>
                              )}
                            </div>
                          </td>
                        </tr>
                      );
                    });
                  })}
                </tbody>
              </table>

              <CarregarMais lista={s.resultado} carregados={s.mostrados} />
            </>
          ))}
        </div>
      </Tela>

      <Folha
        aberta={filtrosAbertos}
        titulo="Filtrar clientes inativos"
        onFechar={() => setFiltrosAbertos(false)}
        rodape={
          <>
            <Button type="button" className="cel-bt alto" onClick={() => { s.limpar(); setFiltrosAbertos(false); }}>
              Limpar
            </Button>
            <Button type="button" className="cel-bt primary alto" onClick={() => { s.aplicar(); setFiltrosAbertos(false); }}>
              Gerar relatório
            </Button>
          </>
        }
      >
        <div className="rel16-folha-stack">
          <div className="fin14-grupo">
            <span className="fin14-rotulo" aria-hidden="true">Sem compras há</span>
            <Pilulas
              rotulo="Sem compras há"
              valor={s.personalizado ? "personalizado" : s.rascunho.dias_inativo}
              aoEscolher={(v) => {
                if (v === "personalizado") {
                  s.setPersonalizado(true);
                  return;
                }
                s.setPersonalizado(false);
                s.atualizar("dias_inativo", v);
              }}
              opcoes={[
                ...FAIXAS_INATIVOS.map((d) => ({ valor: d, rotulo: `${d} dias` })),
                { valor: "personalizado", rotulo: "Personalizado" },
              ]}
            />
          </div>
          {s.personalizado && (
            <Field label="Dias sem comprar">
              <InputInteiro
                min={1}
                max={3650}
                required
                value={inteiroDoTexto(s.rascunho.dias_inativo)}
                onChange={(n) => s.atualizar("dias_inativo", n === null ? "" : String(n))}
                aria-label="Dias sem comprar"
              />
            </Field>
          )}
          <Field label="Loja">
            <Select
              value={s.rascunho.loja_id}
              onChange={(e) => s.atualizar("loja_id", e.target.value)}
              options={[{ value: "todas", label: "Todas as lojas" }, ...(s.lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))]}
            />
          </Field>
          <Field label="Vendedor">
            <SelectBusca
              value={s.rascunho.vendedor_id}
              onChange={(e) => s.atualizar("vendedor_id", e.target.value)}
              placeholder="Todos"
              options={(s.vendedores.data?.items ?? []).map((v) => ({ value: v.id, label: v.nome }))}
            />
          </Field>
          <Field label="Mínimo de compras" hint={`Nos ${s.resumo?.meses ?? 12} meses antes da última compra`}>
            <InputInteiro
              min={1}
              max={10000}
              required
              value={inteiroDoTexto(s.rascunho.minimo_compras)}
              onChange={(n) => s.atualizar("minimo_compras", n === null ? "" : String(n))}
            />
          </Field>
        </div>
      </Folha>

      <Folha aberta={exportarAberto} titulo="Exportar ou imprimir" onFechar={() => setExportarAberto(false)}>
        <ul className="cel-acoes">
          <li>
            <button type="button" disabled={!podeExportar} onClick={() => { setExportarAberto(false); void s.exportar("xlsx"); }}>
              <FileXls aria-hidden="true" />
              <span>Planilha (.xlsx)</span>
            </button>
          </li>
          <li>
            <button type="button" disabled={!podeExportar} onClick={() => { setExportarAberto(false); void s.exportar("csv"); }}>
              <FileXls aria-hidden="true" />
              <span>CSV</span>
            </button>
          </li>
          {s.podeImp && (
            <li>
              <button
                type="button"
                disabled={!s.r?.total}
                onClick={() => {
                  setExportarAberto(false);
                  if (s.mostrados < (s.r?.total ?? 0)) s.toast(`Imprimindo os ${s.mostrados} clientes carregados.`);
                  s.imprimir();
                }}
              >
                <Printer aria-hidden="true" />
                <span>PDF / Imprimir</span>
              </button>
            </li>
          )}
        </ul>
      </Folha>

      <Folha aberta={ordenarAberto} titulo="Ordenar clientes inativos" onFechar={() => setOrdenarAberto(false)}>
        <ul className="cel-acoes">
          {COLUNAS_INATIVOS.filter((c) => c.id !== "acoes").map((c) => (
            <li key={c.id}>
              <button
                type="button"
                onClick={() => {
                  s.setOrdem({ campo: c.id, ordem: s.ordem.campo === c.id && s.ordem.ordem === "asc" ? "desc" : "asc" });
                  setOrdenarAberto(false);
                }}
              >
                <span>
                  {c.label}
                  {s.ordem.campo === c.id && <small>{s.ordem.ordem === "asc" ? "Ordem crescente" : "Ordem decrescente"}</small>}
                </span>
              </button>
            </li>
          ))}
        </ul>
      </Folha>

      <FolhaDeAcoes aberta={maisAberto} onFechar={() => setMaisAberto(false)} acoes={acoesMais} />
    </div>
  );
}
