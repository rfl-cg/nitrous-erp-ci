// Relatório de Promoção por e-mail no celular (CEL-16B): métricas, funil de entrega, vendas após o clique e destinatários.
import { Users } from "@phosphor-icons/react";
import { useRef } from "react";
import { brl } from "../../../lib/format";
import { EsqueletoLista, SemConexao } from "../../../ui/celular/Estados";
import { Linha } from "../../../ui/celular/Linha";
import { BuscaCelular } from "../../../ui/celular/ListaCelular";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { useLayer } from "../../../ui/layers";
import { LinkPublico } from "../../../ui/LinkPublico";
import { BotoesPagina } from "../../../ui/Paginacao";
import { Button, Empty, Field, Select } from "../../../ui/ui";
import {
  EVENTOS_RELATORIO,
  POR_PAGINA_DEST,
  useCampanhaRelatorio,
  type CampanhaMarketing,
  type FiltroEventoRelatorio,
} from "../campanhas-regras";
import "./marketing-celular.css";

/** Camada do relatório montada antes de qualquer folha (defeito n). */
function CamadaDoRelatorio({ aoVoltar }: { aoVoltar: () => void }) {
  const ref = useRef<HTMLSpanElement>(null);
  useLayer(true, ref, aoVoltar, false, true);
  return <span ref={ref} hidden />;
}

export function CampanhaRelatorioCelular({ campanha, abertura, fechar }: { campanha: CampanhaMarketing; abertura: number; fechar: () => void }) {
  const r = useCampanhaRelatorio(campanha.id, abertura);
  const dados = r.q.data;

  return (
    <div className="mk-cel">
      <CamadaDoRelatorio aoVoltar={fechar} />
      <Tela
        nome={`mk-campanha-rel:${campanha.id}`}
        testid="mk-relatorio-celular"
        topo={<Topo titulo={campanha.nome} subtitulo="Relatório da promoção" aoVoltar={fechar} />}
      >
        <section className="cel-cartao mk-cel-cartao">
          <LinkPublico tipo="campanha" id={campanha.id} pode={r.podeLink} />
        </section>

        {r.semRede ? (
          <section className="cel-cartao mk-cel-cartao">
            <SemConexao detalhe="Conecte-se à internet para consultar o relatório da promoção." />
            <Button type="button" className="cel-bt" onClick={() => void r.q.refetch()}>
              Tentar novamente
            </Button>
          </section>
        ) : (
          <>
            {estadoDaLista(r.q, false) === "erro" && <ErroCarregar q={r.q} oque="o relatório da promoção" />}
            <AvisoAtualizar q={r.q} />
            {r.q.isLoading && <EsqueletoLista linhas={4} />}
          </>
        )}

        {dados && (
          <>
            <dl className="mk-cel-metricas" aria-label="Indicadores da promoção">
              {(
                [
                  ["Enviados", dados.enviados],
                  ["Entregues", dados.entregues],
                  ["Abertos", dados.abertos],
                  ["Clicados", dados.clicados],
                  ["Devolvidos", dados.devolvidos],
                  ["Descadastros", dados.descadastrados],
                  ["Spam", dados.spam],
                ] as const
              ).map(([label, valor]) => (
                <div key={label}>
                  <dt>{label}</dt>
                  <dd>{valor}</dd>
                </div>
              ))}
            </dl>

            <section className="cel-cartao mk-cel-cartao">
              <h2>Funil de entrega</h2>
              <dl className="mk-cel-dl">
                <div>
                  <dt>Atendem às condições</dt>
                  <dd>{dados.funil.atendem}</dd>
                </div>
                <div>
                  <dt>E-mail válido</dt>
                  <dd>{dados.funil.com_email}</dd>
                </div>
                <div>
                  <dt>Com consentimento</dt>
                  <dd>{dados.funil.com_consentimento}</dd>
                </div>
                <div>
                  <dt>Fora da lista de bloqueio</dt>
                  <dd>{dados.funil.fora_do_bloqueio}</dd>
                </div>
              </dl>
            </section>

            <section className="cel-cartao mk-cel-cartao">
              <h2>Vendas depois do clique</h2>
              <p className="mk-cel-texto">
                <strong>{dados.vendas} vendas</strong> · <strong>{brl(Number(dados.valor_vendas))}</strong> · Até 7 dias após o clique
              </p>
            </section>

            <Recolhivel titulo="Aberturas por dia" classe="mk-cel-rec">
              <p className="mk-cel-texto">Aberturas são estimadas. Aplicativos de e-mail podem abrir mensagens automaticamente.</p>
              {dados.aberturas?.length ? (
                <dl className="mk-cel-dl">
                  {dados.aberturas.map((d) => (
                    <div key={d.dia}>
                      <dt>{d.dia}</dt>
                      <dd>{d.total}</dd>
                    </div>
                  ))}
                </dl>
              ) : (
                <p className="mk-cel-texto">Nenhuma abertura registrada.</p>
              )}
            </Recolhivel>

            <Recolhivel titulo="Cliques por link" classe="mk-cel-rec">
              {dados.links?.length ? (
                <dl className="mk-cel-dl">
                  {dados.links.map((l) => (
                    <div key={l.url}>
                      <dt>{l.url}</dt>
                      <dd>{l.total}</dd>
                    </div>
                  ))}
                </dl>
              ) : (
                <p className="mk-cel-texto">Nenhum clique registrado.</p>
              )}
            </Recolhivel>

            <Secao titulo="Destinatários">
              <div className="mk-cel-form">
                <BuscaCelular rotulo="Buscar destinatário" valor={r.busca} aoMudar={r.mudarBusca} />
                <Field label="Evento ou situação">
                  <Select
                    value={r.filtro}
                    placeholder="Todos"
                    options={Object.entries(EVENTOS_RELATORIO).map(([value, label]) => ({ value, label }))}
                    onChange={(e) => r.mudarFiltro(e.target.value as FiltroEventoRelatorio | "")}
                  />
                </Field>
                {dados.destinatarios.items?.length ? (
                  <ul className="cel-cartao cel-lista" aria-label="Lista de destinatários">
                    {dados.destinatarios.items.map((d) => (
                      <Linha
                        key={d.id}
                        titulo={d.email}
                        situacao={{
                          texto: EVENTOS_RELATORIO[d.situacao as FiltroEventoRelatorio] ?? d.situacao,
                          tom: d.situacao === "entregue" || d.situacao === "aberto" || d.situacao === "clicado" ? "sucesso" : d.situacao === "erro" || d.situacao === "devolvido" || d.situacao === "spam" ? "perigo" : "neutro",
                        }}
                      />
                    ))}
                  </ul>
                ) : (
                  <Empty icon={<Users className="ic" />} title="Nenhum destinatário encontrado." />
                )}
                {dados.destinatarios.total > POR_PAGINA_DEST && (
                  <div className="mk-cel-paginacao">
                    <BotoesPagina pagina={r.pagina} total={dados.destinatarios.total} tamanho={POR_PAGINA_DEST} paginar={r.setPagina} />
                  </div>
                )}
              </div>
            </Secao>
          </>
        )}
      </Tela>
    </div>
  );
}
