// Importar retorno de boletos no celular (CEL-14B): envio do arquivo CNAB, histórico de retornos e
// conferência item a item em cartões (sem tabela larga), com campos editáveis e confirmação protegida.
import { CheckCircle, CloudArrowUp } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useId } from "react";
import { brl, contagem, dataHoraBR, plural } from "../../../lib/format";
import { n2 } from "../../../lib/numeros";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { AreaDeSoltar } from "../../../ui/AreaDeSoltar";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { Linha } from "../../../ui/celular/Linha";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { AvisoHomologacao, BancosCompativeis } from "../boletoComum";
import { diferencaRetorno, edicaoInicialRetorno, FORMATOS_RETORNO, OCORRENCIA_RETORNO, RESULTADO_RETORNO, useBoletoRetorno } from "../boletosRegras";
import { dataBRd, OQUE } from "../comum";
import { EstadoSemConexao14b, tomDaCor } from "./comum-14b";
import "./fin-cel-14b.css";

export default function BoletoRetornoCelular() {
  const nav = useNavigate();
  const r = useBoletoRetorno();
  const idForma = useId();
  const emConferenciaPendente = !!r.ret && !r.concluido && r.ret.baixados + r.ret.atualizados === 0;
  const saida = useSaidaSegura(emConferenciaPendente);

  if (r.ret) {
    const ret = r.ret;
    const voltar = async () => {
      if (emConferenciaPendente && !(await saida.confirmar())) return;
      r.setRet(null);
    };
    return (
      <div className="fin14-cel">
        <Tela
          nome="boletos-retorno-conferencia"
          testid="retorno-conferencia"
          topo={
            <Topo
              titulo={r.concluido ? "Retorno processado" : "Conferir retorno"}
              subtitulo={`${ret.arquivo_nome} · ${ret.ocorrencias} ${plural(ret.ocorrencias, "ocorrência", "ocorrências")}`}
              aoVoltar={() => void voltar()}
            />
          }
          rodape={
            r.concluido ? (
              <RodapeTarefa
                acao={{
                  rotulo: "Fechar",
                  testid: "retorno-voltar",
                  aoTocar: () => {
                    r.setRet(null);
                  },
                }}
              />
            ) : (
              <RodapeTarefa
                resumo={{
                  rotulo: `${r.marcados.length} ${plural(r.marcados.length, "boleto marcado", "boletos marcados")}`,
                  valor: brl(r.totalMarcado),
                }}
                secundaria={{
                  rotulo: ret.baixados + ret.atualizados > 0 ? "Fechar" : "Descartar",
                  testid: "retorno-voltar",
                  aoTocar: () => void r.descartar(),
                }}
                acao={{
                  rotulo: `Baixar ${r.marcados.length} ${plural(r.marcados.length, "boleto", "boletos")}`,
                  icone: CheckCircle,
                  testid: "retorno-baixar",
                  carregando: r.ocupado,
                  rotuloCarregando: "Baixando…",
                  aoTocar: () => r.aplicar(),
                }}
              />
            )
          }
        >
          <div className="fin14-cartao">
            <p className="fin14-mudo">
              {ret.banco_nome} · {ret.formato.replace("cnab", "CNAB ")}
              {ret.data_arquivo ? ` · gerado em ${dataBRd(ret.data_arquivo)}` : ""}
            </p>
            <p className="fin14-mudo" data-testid="retorno-marcados">
              {r.concluido
                ? `${contagem(ret.baixados, "baixado", "baixados")} · ${ret.atualizados} ${plural(ret.atualizados, "atualizado", "atualizados")}`
                : `${r.marcados.length} ${plural(r.marcados.length, "boleto marcado", "boletos marcados")} para baixa`}
            </p>
          </div>

          <AvisoHomologacao texto={ret.aviso} />

          <ul className="cel-cartao cel-lista" aria-label={r.concluido ? "Retorno processado" : "Conferir retorno"}>
            {r.itens.map((l) => {
              const e = r.ed[l.id] ?? edicaoInicialRetorno(l);
              const pode = l.acao === "baixar" && !r.concluido;
              const dif = diferencaRetorno(l, e);
              const oc = OCORRENCIA_RETORNO[l.tipo] ?? OCORRENCIA_RETORNO.outra;
              const numBol = l.boleto_nosso_numero || l.nosso_numero;
              const idData = `ret-data-${l.id}`;
              const idJuros = `ret-juros-${l.id}`;
              const idDesc = `ret-desc-${l.id}`;
              const idTar = `ret-tar-${l.id}`;
              return (
                <li key={l.id} className="fin14-ret-card" data-testid="linha-retorno" data-tipo={l.tipo}>
                  <div className="fin14-ret-cab">
                    <label className="fin14-check-alvo">
                      <input
                        type="checkbox"
                        className="fin14-check"
                        disabled={!pode}
                        checked={!!e.baixar && pode}
                        onChange={(x) => r.mudar(l.id, { baixar: x.target.checked })}
                        aria-label={`Baixar boleto ${numBol}`}
                      />
                    </label>
                    <div className="fin14-ret-info">
                      <div className="fin14-check-topo">
                        <strong>{l.cliente || `Boleto nº ${numBol}`}</strong>
                        <span>{brl(l.valor_titulo)}</span>
                      </div>
                      <span className="fin14-check-sub">
                        Boleto nº {numBol}
                        {l.lancamento_numero > 0 ? ` · Recebimento nº ${l.lancamento_numero}` : ""}
                        {l.vencimento ? ` · Vencimento ${dataBRd(l.vencimento)}` : ""}
                      </span>
                      <span className="fin14-check-sub">
                        <span className="cel-situacao" data-tom={tomDaCor(oc.cor)}>
                          {oc.rotulo}
                        </span>
                        {l.resultado !== "pendente" && ` · ${RESULTADO_RETORNO[l.resultado]}`}
                        {l.resultado === "pendente" && l.acao === "atualizar" && " · Atualiza o boleto"}
                      </span>
                      {l.motivo && <span className="fin14-check-sub">{l.motivo}</span>}
                    </div>
                  </div>

                  {pode ? (
                    <>
                      <div className="fin14-par">
                        <div className="fin14-campo">
                          <label htmlFor={idData}>Pago em</label>
                          <input id={idData} type="date" value={e.data} onChange={(x) => r.mudar(l.id, { data: x.target.value })} />
                        </div>
                        <div className="fin14-campo">
                          <label htmlFor={idTar}>Tarifa</label>
                          <input id={idTar} inputMode="decimal" value={e.tarifa} onChange={(x) => r.mudar(l.id, { tarifa: x.target.value })} />
                        </div>
                        <div className="fin14-campo">
                          <label htmlFor={idJuros}>Juros</label>
                          <input id={idJuros} inputMode="decimal" value={e.juros} onChange={(x) => r.mudar(l.id, { juros: x.target.value })} />
                        </div>
                        <div className="fin14-campo">
                          <label htmlFor={idDesc}>Desconto</label>
                          <input id={idDesc} inputMode="decimal" value={e.desconto} onChange={(x) => r.mudar(l.id, { desconto: x.target.value })} />
                        </div>
                      </div>
                      <div className="fin14-ret-dif">
                        <span className="fin14-mudo">Diferença</span>
                        <strong className={`fin14-num ${Math.abs(dif) < 0.005 ? "" : "fin14-neg"}`}>{n2(dif)}</strong>
                      </div>
                    </>
                  ) : (
                    l.tipo === "liquidada" && (
                      <span className="fin14-check-sub">
                        Pago em {dataBRd(l.data_ocorrencia)} · Tarifa {brl(l.tarifa)} · Juros {brl(l.juros)} · Desconto {brl(l.desconto)}
                      </span>
                    )
                  )}

                  {pode && dif <= -0.005 && (
                    <p className="fin14-alerta" data-testid="baixa-parcial">
                      Baixa parcial: ficam {brl(-dif)} em aberto
                    </p>
                  )}
                  {(l.mensagem || l.aviso) && <p className="fin14-alerta">{l.mensagem || l.aviso}</p>}
                </li>
              );
            })}
          </ul>

          {!r.concluido && (
            <Recolhivel titulo="Regras de baixa do retorno" classe="fin14-rec">
              <div className="fin14-stack">
                <p className="fin14-mudo">
                  <b>Pago:</b> baixa o recebimento do boleto com juros, desconto e tarifa informados pelo banco.
                </p>
                <p className="fin14-mudo">
                  <b>Pago a menos:</b> baixa parcial; o restante permanece em aberto. <b>Pago a mais</b> aguarda conferência.
                </p>
                <p className="fin14-mudo">
                  <b>Entrada confirmada, rejeitado, baixado e protestado:</b> atualiza apenas a situação do boleto.
                </p>
              </div>
            </Recolhivel>
          )}
          {saida.node}
          {r.confirmNode}
        </Tela>
      </div>
    );
  }

  const estadoHist = estadoDaLista(r.historico, !r.historico.data?.items.length);
  const semRedeHist = !r.historico.data && r.historico.isPaused && !r.historico.isError;

  return (
    <div className="fin14-cel">
      <Tela
        nome="boletos-retorno"
        topo={<Topo titulo="Importar retorno" subtitulo="Arquivo devolvido pelo banco" aoVoltar={() => void nav({ to: "/financeiro/boletos" })} />}
        rodape={
          <RodapeTarefa
            secundaria={{ rotulo: "Cancelar", aoTocar: () => void nav({ to: "/financeiro/boletos" }) }}
            acao={{
              rotulo: "Carregar arquivo",
              testid: "retorno-carregar",
              carregando: r.ocupado,
              rotuloCarregando: "Carregando…",
              aoTocar: () => r.carregar(),
            }}
          />
        }
      >
        <ErroApoio consultas={[[r.formas.consulta, OQUE.formas]]} />

        <div className="fin14-cartao">
          <div className="fin14-campo">
            <label htmlFor={idForma}>Forma de pagamento *</label>
            <select id={idForma} value={r.forma} onChange={(e) => r.setForma(e.target.value)} data-testid="retorno-forma">
              <option value="">Selecione</option>
              {r.formas.data.map((f) => (
                <option key={f.id} value={f.id}>
                  {f.nome}
                </option>
              ))}
            </select>
            {r.erros.forma && (
              <p className="fin14-erro" role="alert">
                {r.erros.forma}
              </p>
            )}
          </div>

          <AreaDeSoltar className="dropzone" classeSobre="over" aceita={FORMATOS_RETORNO} onArquivos={(f) => r.setArquivo(f[0] ?? null)} testidArquivo="retorno-arquivo">
            <CloudArrowUp className="ic" style={{ width: 28, height: 28 }} />
            <div>
              <b>{r.arquivo ? r.arquivo.name : "Selecione o arquivo de retorno"}</b>
              <small>Formatos aceitos: .RET, .TXT, .CRT, .SAI, .RST, .CED, .R02 e .R03</small>
            </div>
          </AreaDeSoltar>
          {r.erros.arquivo && (
            <p className="fin14-erro" role="alert" data-testid="retorno-erro">
              {r.erros.arquivo}
            </p>
          )}
        </div>

        {semRedeHist ? (
          <EstadoSemConexao14b aoTentar={() => void r.historico.refetch()} />
        ) : estadoHist === "carregando" ? (
          <EsqueletoLista linhas={2} />
        ) : estadoHist === "erro" ? (
          <ErroCarregar q={r.historico} oque="os retornos importados" />
        ) : (
          (r.historico.data?.items ?? []).length > 0 && (
            <Secao titulo="Retornos importados">
              <ul className="cel-cartao cel-lista" aria-label="Retornos importados">
                {(r.historico.data?.items ?? []).map((item) => (
                  <Linha
                    key={item.id}
                    testid="linha-retorno-importado"
                    titulo={item.arquivo_nome}
                    secundaria={`${item.forma_nome} · ${dataHoraBR(item.criado_em)} · ${item.ocorrencias} ${plural(item.ocorrencias, "ocorrência", "ocorrências")}`}
                    situacao={{
                      texto: item.status === "processado" ? "Processado" : "Em conferência",
                      tom: item.status === "processado" ? "sucesso" : "aviso",
                    }}
                    seta
                    aoTocar={() => void r.abrirPorId(item.id)}
                  />
                ))}
              </ul>
            </Secao>
          )
        )}

        <Recolhivel titulo="Como funciona o retorno" classe="fin14-rec">
          <div className="fin14-stack">
            <p className="fin14-mudo">Envie o arquivo CNAB 240 ou CNAB 400 baixado do internet banking para conferir e baixar os pagamentos de uma só vez. O mesmo arquivo nunca baixa duas vezes.</p>
            <p className="fin14-mudo">
              <BancosCompativeis />
            </p>
          </div>
        </Recolhivel>
        {r.confirmNode}
      </Tela>
    </div>
  );
}
