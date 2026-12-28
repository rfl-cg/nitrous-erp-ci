// Lista de ajustes de estoque no celular (CEL-12): agrupada por data, filtros em folha, detalhe em folha e «Zerar estoque…».
import { CalendarBlank, DotsThreeVertical, Funnel, Plus, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useId, useState } from "react";
import { diaISO, type Periodo } from "../../../lib/datas";
import { msgErroSimples } from "../../../lib/erro";
import { doEndereco, periodoDoEndereco } from "../../../lib/filtro-endereco";
import { brl, dataHoraBR, plural } from "../../../lib/format";
import { useFormatosGerais } from "../../../lib/gerais";
import { useLojas } from "../../../lib/listas-apoio";
import { OQUE } from "../../../lib/nomes-apoio";
import { comUnidade } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { api, useCan, useMe } from "../../../lib/session";
import { useListaPaginada } from "../../../lib/useListaPaginada";
import { Folha, FolhaDeAcoes, FolhaDeFiltros, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Linha, type Tom } from "../../../ui/celular/Linha";
import { ListaCelular, porData } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../../ui/ErroCarregar";
import { LinhaProduto } from "../../../ui/LinhaProduto";
import { Button, Spinner, useToast } from "../../../ui/ui";
import { useAcaoUnica } from "../../../ui/useAcaoUnica";
import { periodoDoMes, VazioPeriodo } from "../comum";
import { EstadoSemConexao, FiltroPeriodoCelular } from "./comum-celular";
import "./estoque-celular.css";
import type { Schemas } from "@nitrous/api-client";

const TIPO_AJUSTE: Record<string, { rotulo: string; tom: Tom }> = {
  entrada: { rotulo: "Entrada", tom: "sucesso" },
  saida: { rotulo: "Saída", tom: "perigo" },
  zerar: { rotulo: "Estoque zerado", tom: "aviso" },
};

export default function AjustesCelular() {
  const fmt = useFormatosGerais();
  const can = useCan();
  const me = useMe();
  const lojas = useLojas();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();

  const [periodo, setPeriodo] = useState<Periodo>(() => periodoDoEndereco() ?? periodoDoMes());
  const [lojaId, setLojaId] = useState(() => doEndereco("loja_id") || doEndereco("loja"));
  const [tipo, setTipo] = useState(() => doEndereco("tipo"));
  const [aberto, setAberto] = useState<string | null>(() => doEndereco("abrir") || null);
  const [filtrosAbertos, setFiltrosAbertos] = useState(false);
  const [maisAberto, setMaisAberto] = useState(false);
  const [zerarAberto, setZerarAberto] = useState(false);
  const [obsZerar, setObsZerar] = useState("");
  const idLoja = useId();
  const idObsZerar = useId();

  const loja = lojaId || me.data?.loja_atual?.id || "";
  const query = {
    loja_id: loja || undefined,
    tipo: (tipo || undefined) as "entrada" | "saida" | "zerar" | undefined,
    de: periodo.de || undefined,
    ate: periodo.ate || undefined,
  };
  const lista = useListaPaginada(
    ["ajustes-cel", query],
    (page, per_page) => api.call(api.client.GET("/ajustes-estoque", { params: { query: { ...query, page, per_page } } })),
    { enabled: !!loja },
  );
  const det = useQuery({
    queryKey: ["ajuste", aberto],
    enabled: !!aberto,
    queryFn: () => api.call(api.client.GET("/ajustes-estoque/{id}", { params: { path: { id: aberto! } } })),
  });
  const detalhe = det.data?.id === aberto ? det.data : undefined;

  const { executar: confirmarZerar, ocupado: zerando } = useAcaoUnica(async () => {
    try {
      const a = await api.call(api.client.POST("/ajustes-estoque/zerar", { body: { observacoes: obsZerar } }));
      toast(`Ajuste nº ${a.numero} criado · ${a.qtd_itens} ${plural(a.qtd_itens, "produto zerado", "produtos zerados")}`);
      setZerarAberto(false);
      setObsZerar("");
      void qc.invalidateQueries({ queryKey: ["ajustes"] });
      void qc.invalidateQueries({ queryKey: ["ajustes-cel"] });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível zerar agora."), "erro");
    }
  });

  const acoesMais: AcaoDaFolha[] = [
    { rotulo: "Filtrar ajustes", icone: Funnel, aoTocar: () => setFiltrosAbertos(true) },
    ...(can("estoque.ajustes.zerar")
      ? [{ rotulo: "Zerar estoque…", icone: Trash, perigo: true, aoTocar: () => setZerarAberto(true) }]
      : []),
  ];

  const itens = lista.data?.items ?? [];
  const semRede = !lista.data && (lista.isPaused || (lista.isError && ehErroDeRede(lista.error)));

  return (
    <div className="est-cel">
      <Tela
        nome="estoque-ajustes"
        topo={
          <Topo
            titulo="Ajustes de estoque"
            subtitulo={periodo.rotulo}
            aoTocarSubtitulo={() => setFiltrosAbertos(true)}
            aoVoltar={() => window.history.back()}
            acoes={[
              can("estoque.ajustes.criar")
                ? { rotulo: "Novo ajuste", icone: Plus, aoTocar: () => void nav({ to: "/estoque/ajustes/novo" }) }
                : undefined,
              { rotulo: "Mais ações", icone: DotsThreeVertical, abre: "dialog", aoTocar: () => setMaisAberto(true) },
            ]}
          />
        }
      >
        <ErroApoio consultas={[[lojas, OQUE.lojas]]} />
        <div className="est-pilulas">
          <Pilulas
            rotulo="Movimentação"
            valor={tipo}
            aoEscolher={setTipo}
            opcoes={[
              { valor: "", rotulo: "Todos" },
              { valor: "entrada", rotulo: "Entrada" },
              { valor: "saida", rotulo: "Saída" },
              { valor: "zerar", rotulo: "Estoque zerado" },
            ]}
          />
        </div>

        {semRede ? (
          <EstadoSemConexao aoTentar={() => void lista.refetch()} />
        ) : (
          <ListaCelular
            consulta={lista}
            oque="os ajustes"
            rotulo="Ajustes de estoque"
            itens={itens}
            chave={(a) => a.id}
            grupos={porData((a: Schemas["Ajuste"]) => diaISO(a.criado_em))}
            paginacao={lista}
            vazio={
              <VazioPeriodo
                periodo={periodo}
                ultimoEm={lista.data?.ultimo_em}
                oque="ajuste de estoque"
                artigo="o"
                onVer={setPeriodo}
                icon={<CalendarBlank className="ic" />}
                acao={
                  can("estoque.ajustes.criar") && (
                    <Button className="cel-bt primary" onClick={() => void nav({ to: "/estoque/ajustes/novo" })} data-testid="novo-ajuste">
                      Novo ajuste de estoque
                    </Button>
                  )
                }
              />
            }
            linha={(a) => {
              const info = TIPO_AJUSTE[a.tipo] ?? { rotulo: a.tipo, tom: "neutro" as Tom };
              const sec = [`${a.qtd_itens} ${a.qtd_itens === 1 ? "produto" : "produtos"}`, a.feito_por, a.observacoes].filter(Boolean).join(" · ");
              return (
                <Linha
                  titulo={`Ajuste nº ${a.numero}`}
                  secundaria={sec}
                  valor={a.total ? brl(a.total) : undefined}
                  situacao={{ texto: info.rotulo, tom: info.tom }}
                  aoTocar={() => setAberto(a.id)}
                />
              );
            }}
          />
        )}
      </Tela>

      <FolhaDeAcoes aberta={maisAberto} onFechar={() => setMaisAberto(false)} acoes={acoesMais} />

      <FolhaDeFiltros
        aberta={filtrosAbertos}
        titulo="Filtrar ajustes"
        onFechar={() => setFiltrosAbertos(false)}
        onLimpar={() => {
          setPeriodo(periodoDoMes());
          setLojaId("");
          setTipo("");
        }}
        onAplicar={() => setFiltrosAbertos(false)}
        rotuloAplicar="Aplicar filtros"
      >
        <div className="est-filtros">
          <FiltroPeriodoCelular valor={periodo} aoMudar={setPeriodo} />
          {(lojas.data ?? []).length > 1 && (
            <div className="est-campo">
              <label htmlFor={idLoja}>Loja</label>
              <select id={idLoja} value={lojaId} onChange={(e) => setLojaId(e.target.value)}>
                <option value="">Loja atual</option>
                {(lojas.data ?? []).map((l) => (
                  <option key={l.id} value={l.id}>
                    {l.nome}
                  </option>
                ))}
              </select>
            </div>
          )}
        </div>
      </FolhaDeFiltros>

      <Folha aberta={!!aberto} titulo={detalhe ? `Ajuste nº ${detalhe.numero}` : "Ajuste de estoque"} onFechar={() => setAberto(null)} testid="folha-ajuste">
        {det.isLoading && !detalhe && <Spinner />}
        {erroDoDetalhe(det) && <ErroCarregar q={det} oque="o ajuste" />}
        {detalhe && (
          <div className="est-filtros">
            <p className="est-mudo">
              {dataHoraBR(detalhe.criado_em)} · {detalhe.loja_nome} · {detalhe.feito_por}
            </p>
            <div className="est-selos">
              <span className={`status ${detalhe.tipo === "entrada" ? "s-ok" : detalhe.tipo === "saida" ? "s-cancel" : "s-wait"}`}>
                {TIPO_AJUSTE[detalhe.tipo]?.rotulo ?? detalhe.tipo}
              </span>
              {detalhe.motivo_perda && (
                <span className="pill-t" data-testid="motivo-ajuste">
                  Perda: {detalhe.motivo_perda}
                </span>
              )}
            </div>
            <div className="cel-cartao">
              <ul className="lp-lista" aria-label={`Itens do ajuste nº ${detalhe.numero}`}>
                {detalhe.itens?.map((it) => (
                  <LinhaProduto
                    key={it.item_id + it.tipo}
                    foto={it.foto_id}
                    nome={it.nome}
                    colunas={[
                      {
                        titulo: it.tipo === "entrada" ? "Entrada" : "Saída",
                        valor: `${it.tipo === "entrada" ? "+" : "−"}${comUnidade(fmt.qtd(it.quantidade), it.unidade)}`,
                        tom: it.tipo === "entrada" ? "ok" : "perigo",
                      },
                      !!it.custo_unit && { titulo: "Custo", valor: fmt.valorUnit(it.custo_unit) },
                      !!it.subtotal && { titulo: "Total", valor: brl(it.subtotal) },
                    ]}
                  />
                ))}
              </ul>
            </div>
            <dl className="est-totais">
              <div>
                <dt>Frete</dt>
                <dd>{brl(detalhe.frete)}</dd>
              </div>
              {detalhe.total && (
                <div className="est-total-linha">
                  <dt>Total</dt>
                  <dd>{brl(detalhe.total)}</dd>
                </div>
              )}
            </dl>
            {detalhe.observacoes && (
              <div className="est-grupo">
                <span className="est-rotulo">Observações</span>
                <p className="est-mudo" style={{ whiteSpace: "pre-wrap" }}>
                  {detalhe.observacoes}
                </p>
              </div>
            )}
          </div>
        )}
      </Folha>

      <Folha
        aberta={zerarAberto}
        titulo={`Zerar o estoque da ${me.data?.loja_atual?.nome ?? "loja"}?`}
        onFechar={() => setZerarAberto(false)}
        rodape={
          <>
            <Button className="cel-bt alto" onClick={() => setZerarAberto(false)}>
              Cancelar
            </Button>
            <Button className="cel-bt danger alto" carregando={zerando} onClick={() => void confirmarZerar()} data-testid="confirmar-zerar">
              Zerar estoque
            </Button>
          </>
        }
      >
        <div className="est-filtros">
          <p className="est-mudo">
            Cria um ajuste que zera o saldo de todos os produtos desta loja (saída para saldo positivo, entrada para saldo negativo). O registro fica no histórico.
          </p>
          <div className="est-campo">
            <label htmlFor={idObsZerar}>Observações</label>
            <input id={idObsZerar} value={obsZerar} onChange={(e) => setObsZerar(e.target.value)} placeholder="Ex.: início do inventário" />
          </div>
        </div>
      </Folha>
    </div>
  );
}
