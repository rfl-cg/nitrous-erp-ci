// Lista de contagens no celular (CEL-12): período, contagem cíclica, KPIs (com custo condicionado à permissão),
// nova contagem em folha, «Contar agora» (/campo/contagem) e exportação CSV.
import { Barcode, CalendarBlank, DotsThreeVertical, DownloadSimple, Funnel, Plus } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useId, useState } from "react";
import { lerTodasAsPaginas, salvarCsv } from "../../../lib/csv";
import { diaISO, type Periodo } from "../../../lib/datas";
import { msgErroSimples } from "../../../lib/erro";
import { periodoDoEndereco } from "../../../lib/filtro-endereco";
import { brl, dataHoraBR } from "../../../lib/format";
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
import { Button, useToast } from "../../../ui/ui";
import { useAcaoUnica } from "../../../ui/useAcaoUnica";
import { useExportarCsv } from "../../../ui/useExportarCsv";
import { periodoDoMes, VazioPeriodo } from "../comum";
import { EstadoSemConexao, FiltroPeriodoCelular } from "./comum-celular";
import { ContagemCiclicaCelular } from "./ContagemCiclicaCelular";
import "./estoque-celular.css";
import type { Schemas } from "@nitrous/api-client";

type Resumo = Schemas["ContagemResumo"];

const STATUS: Record<string, { rotulo: string; tom: Tom }> = {
  aberta: { rotulo: "Aberta", tom: "aviso" },
  fechada: { rotulo: "Fechada", tom: "sucesso" },
  desfeita: { rotulo: "Desfeita", tom: "neutro" },
  cancelada: { rotulo: "Cancelada", tom: "perigo" },
};

export default function ContagensCelular() {
  const can = useCan();
  const me = useMe();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();

  const [periodo, setPeriodo] = useState<Periodo>(() => periodoDoEndereco() ?? periodoDoMes());
  const [statusFiltro, setStatusFiltro] = useState("");
  const [abrirNova, setAbrirNova] = useState(false);
  const [filtrosAbertos, setFiltrosAbertos] = useState(false);
  const [maisAberto, setMaisAberto] = useState(false);
  const [nome, setNome] = useState("");
  const [area, setArea] = useState("");
  const idNome = useId();
  const idArea = useId();

  const loja = me.data?.loja_atual?.id;
  const verCustos = can("relatorios.custos.ver");
  const filtros = { loja_id: loja, de: periodo.de || undefined, ate: periodo.ate || undefined };

  const lista = useListaPaginada(
    ["contagens-cel", filtros],
    (page, per_page) => api.call(api.client.GET("/contagens", { params: { query: { ...filtros, page, per_page } } })),
    { enabled: !!loja },
  );

  const { executar: criar, ocupado: salvando } = useAcaoUnica(async () => {
    if (!nome.trim()) return;
    try {
      const c = await api.call(api.client.POST("/contagens", { body: { nome: nome.trim(), area: area.trim() || undefined } }));
      setAbrirNova(false);
      setNome("");
      setArea("");
      toast(`Contagem nº ${c.numero} aberta`);
      void nav({ to: "/estoque/contagens/$id", params: { id: c.id } });
      void qc.invalidateQueries({ queryKey: ["contagens"] });
      void qc.invalidateQueries({ queryKey: ["contagens-cel"] });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível abrir a contagem agora."), "erro");
    }
  });

  const { exportar, exportando } = useExportarCsv(async () => {
    const linhas = [["Nº", "Contagem", "Área", "Aberta em", "Situação", "Produtos", "Com divergência", ...(verCustos ? ["Sobra", "Perda"] : [])]];
    const contagens = await lerTodasAsPaginas((page, per_page) => api.call(api.client.GET("/contagens", { params: { query: { ...filtros, page, per_page } } })), { porPagina: 200, avisar: toast });
    for (const c of contagens) {
      linhas.push([
        String(c.numero),
        c.nome,
        c.area,
        dataHoraBR(c.iniciada_em),
        STATUS[c.status]?.rotulo ?? c.status,
        String(c.produtos),
        String(c.com_diferenca),
        ...(verCustos ? [c.sobra, c.perda] : []),
      ]);
    }
    salvarCsv(linhas, "contagens.csv");
  }, "Não foi possível exportar as contagens.");

  const todos = lista.data?.items ?? [];
  const itens = statusFiltro ? todos.filter((c) => c.status === statusFiltro) : todos;
  const fechadas = todos.filter((c) => c.status === "fechada" || c.status === "desfeita");
  const soma = (f: (c: Resumo) => number) => fechadas.reduce((t, c) => t + f(c), 0);
  const produtos = soma((c) => c.produtos);
  const comDif = soma((c) => c.com_diferenca);
  const bateram = produtos ? Math.round(((produtos - comDif) / produtos) * 100) : null; // guarda-arred: % inteiro, não é dinheiro
  const sobra = soma((c) => Number(c.sobra || 0));
  const perda = soma((c) => Number(c.perda || 0));
  const semRede = !lista.data && (lista.isPaused || (lista.isError && ehErroDeRede(lista.error)));

  const acoesMais: AcaoDaFolha[] = [
    ...(can("estoque.contagens.contar")
      ? [{ rotulo: "Contar agora", icone: Barcode, aoTocar: () => void nav({ to: "/campo/contagem" }) }]
      : []),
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
            acoes={[
              can("estoque.contagens.gerir")
                ? { rotulo: "Nova contagem", icone: Plus, aoTocar: () => setAbrirNova(true) }
                : can("estoque.contagens.contar")
                  ? { rotulo: "Contar agora", icone: Barcode, aoTocar: () => void nav({ to: "/campo/contagem" }) }
                  : undefined,
              { rotulo: "Mais ações", icone: DotsThreeVertical, abre: "dialog", aoTocar: () => setMaisAberto(true) },
            ]}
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

        <div className="est-pilulas">
          <Pilulas
            rotulo="Situação da contagem"
            valor={statusFiltro}
            aoEscolher={setStatusFiltro}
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
              const st = STATUS[c.status] ?? { rotulo: c.status, tom: "neutro" as Tom };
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
                  situacao={{ texto: st.rotulo, tom: st.tom }}
                  seta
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
