// Lista de conciliações bancárias e importação OFX no celular (CEL-14A).
// Reaproveita os ganchos e travas de `../conciliacao-regras.ts` (mesmo estado em `EstadoDaTela` do computador).
import { ArrowsClockwise, CreditCard, DotsThreeVertical, Funnel, Link as LinkIcon, ListChecks, UploadSimple, Warning } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { useId } from "react";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, plural } from "../../../lib/format";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes, FolhaDeFiltros } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { ListaCelular, TotalDaLista } from "../../../ui/celular/ListaCelular";
import { PERIODO_INCOMPLETO, usePeriodoDaFolha } from "../../../ui/celular/PeriodoDaFolha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { BotoesPagina } from "../../../ui/Paginacao";
import { Button, Empty, Motivo, Select, Spinner } from "../../../ui/ui";
import { dataBRd, OQUE, useFinContas } from "../comum";
import { OPEN_FINANCE_MOTIVO, SITUACAO_EXTRATO, useConciliacaoListaEstado, useExtratosListaQuery, useImportarExtrato } from "../conciliacao-regras";
import "./conciliacao-celular.css";

export function ImportarExtratoFolha({ onClose, abertura = 0, escopo = "conc" }: { onClose: () => void; abertura?: number; escopo?: string }) {
  const contas = useFinContas();
  const imp = useImportarExtrato(contas.data?.items ?? [], onClose, abertura, escopo);
  const contaInputId = useId();
  const arquivoInputId = useId();
  const motivoId = useId();

  const fecharDeVerdade = () => {
    imp.limpar();
    onClose();
  };
  const fechar = useFecharComPergunta(imp.sujo, fecharDeVerdade);
  const desabilitado = imp.enviando || imp.lendo || !imp.previa || imp.previa.novas === 0;

  return (
    <>
      <Folha
        aberta
        titulo="Importar extrato bancário"
        onFechar={imp.sujo ? fechar.pedir : fecharDeVerdade}
        rodape={
          <div className="c14-rodape-folha">
            <div className="c14-rodape-bts">
              <button type="button" className="btn ghost cel-bt" onClick={imp.sujo ? fechar.pedir : fecharDeVerdade}>
                Cancelar
              </button>
              <Button
                type="button"
                className="primary cel-bt"
                carregando={imp.enviando}
                disabled={desabilitado}
                aria-describedby={desabilitado && imp.motivoDesabilitado ? motivoId : undefined}
                onClick={() => void imp.importar()}
                data-testid="extrato-importar"
              >
                {imp.previa && imp.previa.novas > 0 ? `Importar ${imp.previa.novas} ${plural(imp.previa.novas, "linha", "linhas")}` : "Importar"}
              </Button>
            </div>
            {desabilitado && imp.motivoDesabilitado && (
              <p id={motivoId} className="c14-motivo" role="note">
                {imp.motivoDesabilitado}
              </p>
            )}
          </div>
        }
      >
        <span ref={fechar.ref} hidden />
        <div className="c14-form">
          <p className="c14-nota">O arquivo é lido aqui e nada é salvo até a confirmação. Formato aceito: .OFX (baixe no internet banking do seu banco).</p>
          <ErroApoio consultas={[[contas, OQUE.contas]]} />
          <div className="c14-grupo">
            <label htmlFor={contaInputId} className="c14-rotulo">
              Conta bancária *
            </label>
            <Select id={contaInputId} value={imp.contaId} onChange={(e) => imp.setConta(e.target.value)} options={imp.opcoes.map((c) => ({ value: c.id, label: c.nome }))} data-testid="extrato-conta" />
          </div>
          <div className="c14-grupo">
            <label htmlFor={arquivoInputId} className="c14-rotulo">
              Arquivo .OFX *
            </label>
            <input
              id={arquivoInputId}
              type="file"
              accept=".ofx,.OFX,application/x-ofx,text/plain"
              onChange={(e) => imp.setArquivo(e.target.files?.[0] ?? null)}
              data-testid="extrato-arquivo"
            />
            {imp.arquivo && (
              <p className="c14-nota" data-testid="extrato-arquivo-nome">
                Arquivo selecionado: <b>{imp.arquivo.name}</b>
              </p>
            )}
          </div>
          {imp.lendo && (
            <p className="c14-nota" style={{ display: "flex", alignItems: "center", gap: 8 }}>
              <Spinner /> Lendo o arquivo…
            </p>
          )}
          {imp.erro && (
            <div className="c14-aviso warn" role="alert" data-testid="extrato-erro">
              <Warning className="ic" aria-hidden="true" /> {imp.erro}
            </div>
          )}
          {imp.previa && (
            <div className="c14-grupo" data-testid="extrato-previa">
              <dl className="c14-dl">
                <div>
                  <dt>Período</dt>
                  <dd>
                    {dataBRd(imp.previa.periodo_inicio)} a {dataBRd(imp.previa.periodo_fim)}
                  </dd>
                </div>
                <div>
                  <dt>Linhas no arquivo</dt>
                  <dd>{imp.previa.linhas}</dd>
                </div>
                <div>
                  <dt>Novas</dt>
                  <dd>
                    <b>{imp.previa.novas}</b>
                  </dd>
                </div>
                <div>
                  <dt>Já importadas</dt>
                  <dd>{imp.previa.ja_importadas}</dd>
                </div>
                <div>
                  <dt>Entradas novas</dt>
                  <dd className="v-in">{brl(imp.previa.creditos)}</dd>
                </div>
                <div>
                  <dt>Saídas novas</dt>
                  <dd className="v-out">{brl(imp.previa.debitos)}</dd>
                </div>
                {imp.previa.saldo_final !== "" && (
                  <div>
                    <dt>Saldo final do banco</dt>
                    <dd>
                      {brl(imp.previa.saldo_final)}
                      {imp.previa.saldo_data && ` em ${dataBRd(imp.previa.saldo_data)}`}
                    </dd>
                  </div>
                )}
                {imp.previa.banco && (
                  <div>
                    <dt>Instituição</dt>
                    <dd>{imp.previa.banco}</dd>
                  </div>
                )}
              </dl>
              {imp.previa.avisos.map((a) => (
                <div className="c14-aviso warn" key={a}>
                  {a}
                </div>
              ))}
              {imp.previa.novas === 0 && <p className="c14-nota">Todas as linhas deste arquivo já estão importadas nesta conta. Nada será duplicado.</p>}
            </div>
          )}
        </div>
      </Folha>
      {fechar.node}
    </>
  );
}

function FiltrosListaFolha({
  abertura,
  conta,
  de,
  ate,
  onFechar,
  aoAplicar,
}: {
  abertura: number;
  conta: string;
  de: string;
  ate: string;
  onFechar: () => void;
  aoAplicar: (f: { conta: string; de: string; ate: string }) => void;
}) {
  const contas = useFinContas();
  const chave = `conc:filtros:ab:${abertura}`;
  const [rConta, setRConta] = useEstadoDaTela(`${chave}:conta`, conta);
  const [rPeriodo, setRPeriodo] = useEstadoDaTela(`${chave}:periodo`, () => ({ de, ate, rotulo: de && ate ? `${dataBRd(de)} a ${dataBRd(ate)}` : "Todo o período" }));
  const [erro, setErro] = useEstadoDaTela(`${chave}:erro`, "");
  const contaId = useId();
  const periodo = usePeriodoDaFolha(rPeriodo, setRPeriodo, "c14");

  const aplicar = () => {
    const d = periodo.digitado();
    if (d === null) {
      setErro(PERIODO_INCOMPLETO);
      return;
    }
    const p = d ?? rPeriodo;
    setErro("");
    aoAplicar({ conta: rConta, de: p.de, ate: p.ate });
    onFechar();
  };

  const limpar = () => {
    const vazio = { de: "", ate: "", rotulo: "Todo o período" };
    setRConta("");
    setRPeriodo(vazio);
    periodo.limpar(vazio);
    setErro("");
  };

  return (
    <FolhaDeFiltros aberta titulo="Filtrar conciliações" onFechar={onFechar} onLimpar={limpar} onAplicar={aplicar} rotuloAplicar="Aplicar filtros">
      <div className="c14-form">
        <ErroApoio consultas={[[contas, OQUE.contas]]} />
        <div className="c14-grupo">
          <label htmlFor={contaId} className="c14-rotulo">
            Conta bancária
          </label>
          <Select id={contaId} value={rConta} onChange={(e) => setRConta(e.target.value)} placeholder="Todas as contas" options={(contas.data?.items ?? []).map((c) => ({ value: c.id, label: c.nome }))} />
        </div>
        {periodo.bloco}
        {erro && (
          <p className="c14-aviso erro" role="alert">
            {erro}
          </p>
        )}
      </div>
    </FolhaDeFiltros>
  );
}

export default function ConciliacaoListaCelular() {
  const nav = useNavigate();
  const s = useConciliacaoListaEstado();
  const lista = useExtratosListaQuery(s.filtro, s.registrosPorPagina);
  const itens = lista.data?.items ?? [];
  const [maisAcoes, setMaisAcoes] = useEstadoDaTela("conc:maisAcoes", false);
  const semRede = (!lista.data || lista.isPlaceholderData) && (lista.isPaused || (lista.isError && ehErroDeRede(lista.error)));
  const total = lista.data?.total;

  return (
    <div className="c14-cel">
      <Tela
        nome="conciliacao"
        topo={
          <Topo
            titulo="Conciliação bancária"
            acoes={[
              { rotulo: "Importar extrato", icone: UploadSimple, aoTocar: () => s.setImportar(true), abre: "dialog" },
              { rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setMaisAcoes(true), abre: "dialog" },
            ]}
          />
        }
      >
        <div className="c14-acoes-topo">
          <button type="button" className="btn primary cel-bt" onClick={() => s.setImportar(true)} data-testid="importar-extrato">
            <UploadSimple className="ic" aria-hidden="true" />
            Importar extrato bancário
          </button>
          <Link to="/financeiro/conciliacao/cartoes" className="btn cel-bt" data-testid="ir-cartoes">
            <CreditCard className="ic" aria-hidden="true" />
            Cartões
          </Link>
          <button
            type="button"
            className="btn ghost cel-bt"
            onClick={() => s.setBusca(true)}
            aria-label={s.filtrosAtivos ? `Filtros (${s.filtrosAtivos})` : "Filtros"}
            data-testid="conc-abrir-filtros"
          >
            <Funnel className="ic" aria-hidden="true" weight={s.filtrosAtivos ? "fill" : "regular"} />
            {s.filtrosAtivos ? `Filtros (${s.filtrosAtivos})` : "Filtros"}
          </button>
        </div>

        <Pilulas
          rotulo="Situação da conciliação"
          valor={s.situacao}
          aoEscolher={s.setSituacao}
          opcoes={SITUACAO_EXTRATO.map((x) => ({ valor: x.value, rotulo: x.label }))}
        />

        <div className="cel-cartao c14-integ">
          <button
            type="button"
            className="btn c14-integ-bt"
            disabled
            title={OPEN_FINANCE_MOTIVO}
            aria-describedby="open-finance-motivo"
            data-testid="open-finance"
          >
            <LinkIcon className="ic" aria-hidden="true" />
            Configurar Open Finance
          </button>
          <Motivo id="open-finance-motivo">{OPEN_FINANCE_MOTIVO}</Motivo>
        </div>

        {lista.data && !lista.isPlaceholderData && !lista.isError && !semRede && total !== undefined && total > 0 && (
          <TotalDaLista
            rotulo={`${total} ${plural(total, "conciliação registrada", "conciliações registradas")}`}
            valor={`${itens.length} ${plural(itens.length, "extrato", "extratos")} nesta página`}
          />
        )}

        {semRede ? (
          <SemConexao detalhe="Reconecte para carregar as conciliações bancárias." />
        ) : (
          <ListaCelular
            consulta={lista}
            oque="as conciliações"
            rotulo="Conciliação bancária"
            itens={itens}
            chave={(x) => x.id}
            vazio={
              <Empty
                icon={<ArrowsClockwise className="ic" />}
                title={s.filtrado ? "Nenhuma conciliação com esse filtro" : "Nenhuma conciliação registrada"}
                text={s.filtrado ? "Limpe os filtros para ver todos os extratos." : "Importe um extrato .OFX para o sistema conciliar os lançamentos do banco com o seu financeiro."}
                action={
                  s.filtrado ? (
                    <button type="button" className="btn cel-bt" onClick={s.limparFiltros}>
                      Limpar filtros
                    </button>
                  ) : (
                    <button type="button" className="btn primary cel-bt" onClick={() => s.setImportar(true)}>
                      <UploadSimple className="ic" aria-hidden="true" />
                      Importar extrato bancário
                    </button>
                  )
                }
              />
            }
            linha={(x) => (
              <Linha
                testid="linha-extrato"
                titulo={x.conta_nome}
                secundaria={`${dataBRd(x.periodo_inicio)} a ${dataBRd(x.periodo_fim)} · ${x.arquivo_nome}`}
                valor={`${x.conciliadas + x.ignoradas} de ${x.linhas}`}
                situacao={{
                  texto: x.situacao === "concluida" ? "Concluída" : "Em andamento",
                  tom: x.situacao === "concluida" ? "sucesso" : "aviso",
                }}
                href={`/financeiro/conciliacao/${x.id}`}
                aoTocar={() => void nav({ to: "/financeiro/conciliacao/$id", params: { id: x.id } })}
                seta
              />
            )}
          />
        )}

        {lista.data && !lista.isError && (lista.data.total ?? 0) > s.registrosPorPagina && (
          <div className="c14-pag">
            <BotoesPagina pagina={s.page} total={lista.data.total} tamanho={s.registrosPorPagina} paginar={s.setPage} botaoClasse="btn ghost" meio={<span>Página {s.page}</span>} />
          </div>
        )}
      </Tela>

      {s.busca && (
        <FiltrosListaFolha
          key={s.buscaAb}
          abertura={s.buscaAb}
          conta={s.conta}
          de={s.de}
          ate={s.ate}
          onFechar={() => s.setBusca(false)}
          aoAplicar={({ conta, de, ate }) => {
            s.setConta(conta);
            s.setDe(de);
            s.setAte(ate);
          }}
        />
      )}

      <FolhaDeAcoes
        aberta={maisAcoes}
        onFechar={() => setMaisAcoes(false)}
        acoes={[
          { rotulo: "Importar extrato bancário", icone: UploadSimple, aoTocar: () => s.setImportar(true) },
          { rotulo: "Conciliação de cartões", icone: CreditCard, aoTocar: () => void nav({ to: "/financeiro/conciliacao/cartoes" }) },
          { rotulo: "Regras salvas", icone: ListChecks, aoTocar: () => void nav({ to: "/financeiro/conciliacao/regras" }) },
        ]}
      />

      {s.importar && <ImportarExtratoFolha onClose={() => s.setImportar(false)} abertura={s.importarAb} escopo="conc" />}
    </div>
  );
}
