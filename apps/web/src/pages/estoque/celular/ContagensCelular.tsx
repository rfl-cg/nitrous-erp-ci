// Lista de contagens no celular (CEL-12): período, contagem cíclica, KPIs (com custo condicionado à permissão),
// nova contagem em folha, «Contar agora» (/campo/contagem) e exportação CSV.
import { Barcode, CalendarBlank, DotsThreeVertical, DownloadSimple, Funnel, Plus } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useId } from "react";
import { diaISO, type Periodo } from "../../../lib/datas";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { periodoDoEndereco } from "../../../lib/filtro-endereco";
import { brl } from "../../../lib/format";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { api, useCan, useMe } from "../../../lib/session";
import { useListaPaginada } from "../../../lib/useListaPaginada";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { Folha, FolhaDeAcoes, FolhaDeFiltros, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Linha, type Tom } from "../../../ui/celular/Linha";
import { ListaCelular, porData } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { Button } from "../../../ui/ui";
import { periodoDoMes, VazioPeriodo } from "../comum";
import { resumoDasContagens, STATUS_CONTAGEM, useExportarContagens, useNovaContagem } from "../contagensRegras";
import { EstadoSemConexao, FiltroPeriodoCelular } from "./comum-celular";
import { ContagemCiclicaCelular } from "./ContagemCiclicaCelular";
import "./estoque-celular.css";
import type { Schemas } from "@nitrous/api-client";

type Resumo = Schemas["ContagemResumo"];
type Situacao = "" | "aberta" | "fechada" | "desfeita" | "cancelada";

export default function ContagensCelular() {
  const can = useCan();
  const me = useMe();
  const nav = useNavigate();

  const [periodo, setPeriodo] = useEstadoDaTela<Periodo>("contagens:periodo", () => periodoDoEndereco() ?? periodoDoMes());
  const [statusFiltro, setStatusFiltro] = useEstadoDaTela<Situacao>("contagens:status", "");
  const [filtrosAbertos, setFiltrosAbertos] = useEstadoDaTela("contagens:filtros-abertos", false);
  const [maisAberto, setMaisAberto] = useEstadoDaTela("contagens:mais-acoes", false);
  const { abrir: abrirNova, setAbrir: setAbrirNova, nome, setNome, area, setArea, criar, salvando } = useNovaContagem();
  const idNome = useId();
  const idArea = useId();

  const loja = me.data?.loja_atual?.id;
  const verCustos = can("relatorios.custos.ver");
  const filtros = { loja_id: loja, de: periodo.de || undefined, ate: periodo.ate || undefined };

  // Os indicadores olham o período inteiro; a lista pede a situação escolhida ao servidor, para paginar o que se vê.
  const todas = useListaPaginada(
    ["contagens-cel", filtros],
    (page, per_page) => api.call(api.client.GET("/contagens", { params: { query: { ...filtros, page, per_page } } })),
    { enabled: !!loja },
  );
  const daSituacao = useListaPaginada(
    ["contagens-cel", { ...filtros, status: statusFiltro }],
    (page, per_page) => api.call(api.client.GET("/contagens", { params: { query: { ...filtros, status: statusFiltro, page, per_page } } })),
    { enabled: !!loja && !!statusFiltro },
  );
  const lista = statusFiltro ? daSituacao : todas;

  const { exportar, exportando } = useExportarContagens(filtros);

  const todos = todas.data?.items ?? [];
  const itens = lista.data?.items ?? [];
  const { fechadas, produtos, bateram, sobra, perda } = resumoDasContagens(todos);
  const semRede = !lista.data && (lista.isPaused || (lista.isError && ehErroDeRede(lista.error)));

  const acoesMais: AcaoDaFolha[] = [
    { rotulo: "Filtrar período", icone: Funnel, aoTocar: () => setFiltrosAbertos(true) },
    ...(todos.length > 0
      ? [{ rotulo: exportando ? "Exportando…" : "Exportar CSV", icone: DownloadSimple, aoTocar: () => void exportar() }]
      : []),
  ];

  return (
    <div className="est-cel">
      <Tela
        nome="estoque-contagens"
        topo={
          <Topo
            titulo="Contagens"
            subtitulo={periodo.rotulo}
            aoTocarSubtitulo={() => setFiltrosAbertos(true)}
            aoVoltar={() => window.history.back()}
            acoes={[{ rotulo: "Mais ações", icone: DotsThreeVertical, abre: "dialog", aoTocar: () => setMaisAberto(true) }]}
          />
        }
      >
        <div className="est-acoes-inline">
          {can("estoque.contagens.gerir") && (
            <Button className="cel-bt primary" onClick={() => setAbrirNova(true)} data-testid="contagem-nova">
              <Plus aria-hidden="true" />
              Nova contagem
            </Button>
          )}
          {can("estoque.contagens.contar") && (
            <Button className="cel-bt" onClick={() => void nav({ to: "/campo/contagem" })} data-testid="contagem-contar-agora">
              <Barcode aria-hidden="true" />
              Contar agora
            </Button>
          )}
        </div>

        <ContagemCiclicaCelular loja={loja} />

        {fechadas.length > 0 && (
          <div className="est-kpis" data-testid="contagens-resumo">
            <div className="est-kpi">
              <span>Produtos contados</span>
              <strong>{produtos}</strong>
            </div>
            <div className="est-kpi">
              <span>Conferem com o sistema</span>
              <strong>{bateram === null ? "—" : `${bateram} %`}</strong>
            </div>
            {verCustos && (
              <div className="est-kpi" data-tom="sucesso">
                <span>Sobra</span>
                <strong>{sobra ? `+${brl(sobra)}` : brl(0)}</strong>
              </div>
            )}
            {verCustos && (
              <div className="est-kpi" data-tom="perigo">
                <span>Perda</span>
                <strong>{perda ? `−${brl(Math.abs(perda))}` : brl(0)}</strong>
              </div>
            )}
          </div>
        )}

        {fechadas.length > 0 && todas.hasNextPage && (
          <p className="est-mudo">
            Indicadores das {todos.length} contagens carregadas, de {todas.data?.total} no período.
          </p>
        )}

        <div className="est-pilulas">
          <Pilulas
            rotulo="Situação da contagem"
            valor={statusFiltro}
            aoEscolher={(v) => setStatusFiltro(v as Situacao)}
            opcoes={[
              { valor: "", rotulo: "Todas" },
              { valor: "aberta", rotulo: "Abertas" },
              { valor: "fechada", rotulo: "Fechadas" },
              { valor: "desfeita", rotulo: "Desfeitas" },
              { valor: "cancelada", rotulo: "Canceladas" },
            ]}
          />
        </div>

        {semRede ? (
          <EstadoSemConexao aoTentar={() => void lista.refetch()} />
        ) : (
          <ListaCelular
            consulta={lista}
            oque="as contagens"
            rotulo="Contagens"
            itens={itens}
            chave={(c) => c.id}
            grupos={porData((c: Resumo) => diaISO(c.iniciada_em))}
            paginacao={lista}
            vazio={
              <VazioPeriodo
                periodo={periodo}
                ultimoEm={lista.data?.ultimo_em}
                oque="contagem de estoque"
                artigo="a"
                onVer={setPeriodo}
                icon={<CalendarBlank className="ic" />}
                acao={
                  can("estoque.contagens.gerir") && (
                    <Button className="cel-bt primary" onClick={() => setAbrirNova(true)}>
                      Abrir uma contagem
                    </Button>
                  )
                }
              />
            }
            linha={(c) => {
              const st = STATUS_CONTAGEM[c.status] ?? { l: c.status, tom: "neutro" as Tom };
              const sec = [
                c.area,
                `${c.produtos} ${c.produtos === 1 ? "produto" : "produtos"}`,
                c.status === "fechada" || c.status === "desfeita" ? `${c.com_diferenca} com divergência` : "",
              ]
                .filter(Boolean)
                .join(" · ");
              return (
                <Linha
                  titulo={`Contagem nº ${c.numero} · ${c.nome}`}
                  secundaria={sec}
                  situacao={{ texto: st.l, tom: st.tom }}
                  seta
                  testid="contagem-linha"
                  href={`/estoque/contagens/${c.id}`}
                  aoTocar={() => void nav({ to: "/estoque/contagens/$id", params: { id: c.id } })}
                />
              );
            }}
          />
        )}
      </Tela>

      <FolhaDeAcoes aberta={maisAberto} onFechar={() => setMaisAberto(false)} acoes={acoesMais} />

      <FolhaDeFiltros
        aberta={filtrosAbertos}
        titulo="Filtrar contagens"
        onFechar={() => setFiltrosAbertos(false)}
        onLimpar={() => {
          setPeriodo(periodoDoMes());
          setStatusFiltro("");
        }}
        onAplicar={() => setFiltrosAbertos(false)}
        rotuloAplicar="Aplicar filtros"
      >
        <FiltroPeriodoCelular valor={periodo} aoMudar={setPeriodo} />
      </FolhaDeFiltros>

      <Folha
        aberta={abrirNova}
        titulo="Nova contagem"
        onFechar={() => setAbrirNova(false)}
        rodape={
          <RodapeTarefa
            secundaria={{ rotulo: "Cancelar", aoTocar: () => setAbrirNova(false) }}
            acao={{
              rotulo: "Abrir contagem",
              rotuloCarregando: "Abrindo…",
              carregando: salvando,
              falta: nome.trim() ? null : { texto: "Informe o nome da contagem", ir: () => document.getElementById(idNome)?.focus() },
              aoTocar: criar,
              testid: "contagem-criar",
            }}
          />
        }
      >
        <div className="est-filtros">
          <div className="est-campo">
            <label htmlFor={idNome}>Nome</label>
            <input id={idNome} value={nome} onChange={(e) => setNome(e.target.value)} maxLength={80} placeholder="Ex.: Inventário de novembro" data-testid="contagem-nome" />
          </div>
          <div className="est-campo">
            <label htmlFor={idArea}>Área ou corredor (opcional)</label>
            <input id={idArea} value={area} onChange={(e) => setArea(e.target.value)} maxLength={80} placeholder="Ex.: Corredor 1" />
            <span className="est-campo-ajuda">Aparece para quem vai contar.</span>
          </div>
          <p className="est-mudo">A contagem é cega: quem conta não vê o saldo do sistema. O estoque só é alterado no fechamento da contagem.</p>
        </div>
      </Folha>
    </div>
  );
}
