// Retorno sobre investimento (ROI) no celular (CEL-16A): desenho `relatorio.webp` / `resultados.webp`.
// Pílulas de tipo, busca com microfone, folha de período (PeriodoDaFolha) e cartões semânticos sem rolagem lateral.
import { Funnel } from "@phosphor-icons/react";
import { useState } from "react";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { FolhaDeFiltros } from "../../../ui/celular/Folha";
import { BuscaCelular } from "../../../ui/celular/ListaCelular";
import { PERIODO_INCOMPLETO, usePeriodoDaFolha } from "../../../ui/celular/PeriodoDaFolha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { Microfone } from "../../../ui/Microfone";
import { Paginacao } from "../../../ui/Paginacao";
import { Empty, useToast } from "../../../ui/ui";
import { periodoDoMes } from "../../estoque/comum";
import { EstadoSemConexao14b } from "../../financeiro/celular/comum-14b";
import {
  cabecalhosROI,
  extrasLinhaROI,
  moedaROI,
  pctROI,
  rotuloBuscaROI,
  TAMANHO_ROI,
  useROI,
  type TipoROI,
} from "../roiRegras";
import "../relatorios.css";
import "./relatorios-celular.css";

export default function RoiCelular() {
  const toast = useToast();
  const s = useROI();
  const [filtrosAbertos, setFiltrosAbertos] = useEstadoDaTela("rel:roi:cel:filtros", false);
  const [rascunhoPeriodo, setRascunhoPeriodo] = useState(s.periodo);
  const periodoFolha = usePeriodoDaFolha(rascunhoPeriodo, setRascunhoPeriodo, "fin14");

  const semRedePausada = !!s.tipo && !s.relatorio.data && s.relatorio.isPaused && !s.relatorio.isError;
  const linhas = s.relatorio.data?.items ?? [];
  const cabecalhos = s.tipo ? cabecalhosROI(s.tipo) : [];

  return (
    <div className="rel-raiz rel16-cel">
      <Tela
        nome="relatorio-roi"
        topo={
          <Topo
            titulo="Retorno sobre investimento"
            subtitulo={s.tipo ? s.periodo.rotulo : undefined}
            aoTocarSubtitulo={s.tipo ? () => { setRascunhoPeriodo(s.periodo); setFiltrosAbertos(true); } : undefined}
            aoVoltar={() => window.history.back()}
            acoes={[
              s.tipo
                ? { rotulo: "Filtrar período", icone: Funnel, abre: "dialog", aoTocar: () => { setRascunhoPeriodo(s.periodo); setFiltrosAbertos(true); } }
                : undefined,
            ]}
          />
        }
      >
        <div className="fin14-stack">
          {!s.tipo ? (
            <Empty title="Sem permissão para consultar ROI" text="Você não tem permissão para consultar ROI." />
          ) : (
            <>
              <nav aria-label="Tipo de investimento">
                <Pilulas
                  rotulo="Tipo de investimento"
                  valor={s.tipo}
                  aoEscolher={(v) => {
                    s.definirAba(v as TipoROI);
                    s.buscar("");
                    s.paginar(1);
                  }}
                  opcoes={s.permitidas.map((p) => ({ valor: p.tipo, rotulo: p.nome }))}
                />
              </nav>

              <BuscaCelular
                rotulo={rotuloBuscaROI(s.tipo)}
                valor={s.busca}
                aoMudar={(t) => { s.buscar(t); s.paginar(1); }}
                ditado={<Microfone aoTexto={(t) => { s.buscar(t); s.paginar(1); }} />}
              />

              {s.tipo === "promocoes" && (
                <p className="fin14-banner">
                  Produtos com desconto no período, comparados aos mesmos produtos no período anterior de igual duração.
                </p>
              )}
              {s.tipo === "compras" && (
                <p className="fin14-banner">
                  Compras emitidas no período e receitas de suas unidades vendidas até a data final.
                </p>
              )}

              <AvisoAtualizar q={s.relatorio} />

              {semRedePausada ? (
                <EstadoSemConexao14b aoTentar={() => void s.relatorio.refetch()} />
              ) : s.relatorio.isPending ? (
                <EsqueletoLista linhas={5} />
              ) : estadoDaLista(s.relatorio, s.relatorio.data?.total === 0) === "erro" ? (
                <ErroCarregar q={s.relatorio} oque="o ROI" />
              ) : s.relatorio.data && (s.relatorio.data.total === 0 ? (
                <Empty title="Nenhum investimento encontrado no período." />
              ) : (
                <>
                  <div className="rel16-meta">
                    <span>
                      {s.relatorio.data.total === 1 ? "1 item no período" : `${s.relatorio.data.total} itens no período`}
                    </span>
                  </div>

                  <table className="rel16-tabela-cards" aria-label="Resultado do ROI">
                    <thead>
                      <tr>
                        {cabecalhos.map((c) => <th key={c} scope="col">{c}</th>)}
                      </tr>
                    </thead>
                    <tbody>
                      {linhas.map((l) => {
                        const valores = [
                          moedaROI(l.receita),
                          moedaROI(l.lucro),
                          moedaROI(l.investimento),
                          pctROI(l.roi_pct),
                          ...extrasLinhaROI(s.tipo!, l),
                        ];
                        return (
                          <tr key={l.id}>
                            <th scope="row" className="rel16-cel-principal">
                              {l.nome}
                              {l.parcial && <small role="note">Custo parcial: sem acesso a todas as lojas</small>}
                            </th>
                            {valores.map((valor, i) => (
                              <td key={cabecalhos[i + 1]} data-label={cabecalhos[i + 1]}>
                                <span className="rel16-val">{valor}</span>
                              </td>
                            ))}
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>

                  <Paginacao pagina={s.pagina} total={s.relatorio.data.total} tamanho={TAMANHO_ROI} paginar={s.paginar} />
                </>
              ))}
            </>
          )}
        </div>
      </Tela>

      <FolhaDeFiltros
        aberta={filtrosAbertos}
        titulo="Filtrar período"
        onFechar={() => setFiltrosAbertos(false)}
        onLimpar={() => {
          const padrao = periodoDoMes();
          periodoFolha.limpar(padrao);
          setRascunhoPeriodo(padrao);
          s.definirPeriodo(padrao);
          s.paginar(1);
          setFiltrosAbertos(false);
        }}
        onAplicar={() => {
          const dig = periodoFolha.digitado();
          if (dig === null) {
            toast(PERIODO_INCOMPLETO, "erro");
            return;
          }
          const final = dig ?? rascunhoPeriodo;
          s.definirPeriodo(final);
          s.paginar(1);
          setFiltrosAbertos(false);
        }}
        rotuloAplicar="Aplicar período"
      >
        <div className="rel16-folha-stack">{periodoFolha.bloco}</div>
      </FolhaDeFiltros>
    </div>
  );
}
