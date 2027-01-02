// Página de detalhe da NFS-e no celular (CEL-15B, desenhos `ficha.webp` + `nota-erro.webp`).
import { ArrowsClockwise, Copy, DotsThreeVertical, DownloadSimple, Envelope, PencilSimple, Printer, Prohibit, Receipt, Trash, Warning, WhatsappLogo } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { rotuloAcaoNotaServico } from "../../../lib/auditoria-rotulos";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, dataHoraBR, formatDoc } from "../../../lib/format";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { RodapeTarefa, type AcaoPrincipal, type AcaoSecundaria } from "../../../ui/celular/Barra";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroCarregar, erroDoDetalhe, estadoDaLista } from "../../../ui/ErroCarregar";
import { LinkPublico } from "../../../ui/LinkPublico";
import { SeloAssinaturaXML } from "../../../ui/SeloAssinaturaXML";
import { Empty, Tabs } from "../../../ui/ui";
import { dataBRd } from "../comum";
import { IMUNIDADES, nomeNatureza, STATUS_NFSE } from "../nfse/comum";
import { useNotaServicoVer, type AbaNotaServicoVer } from "../nfse/nfseRegras";
import { resumoObra } from "../nfse/ObraCampos";
import { EstadoSemConexao15B } from "./comum-15b";
import "../../../ui/celular/formulario.css";
import "./cel-15b.css";

export default function NfseVerCelular({ id }: { id: string }) {
  const s = useNotaServicoVer(id);
  const [maisAberto, setMaisAberto] = useEstadoDaTela(`nfse-ver:${id}:mais`, false);
  const semRede = !s.nota.data && (s.nota.isPaused || (s.nota.isError && ehErroDeRede(s.nota.error)));

  if (s.nota.isLoading) {
    return (
      <div className="f15b">
        <Tela nome={`nfse-ver:${id}`} topo={<Topo titulo="NFS-e" aoVoltar={() => void s.nav({ to: "/fiscal/nfse" })} />}>
          <EsqueletoLista />
        </Tela>
      </div>
    );
  }
  if (semRede) {
    return (
      <div className="f15b">
        <Tela nome={`nfse-ver:${id}`} topo={<Topo titulo="NFS-e" aoVoltar={() => void s.nav({ to: "/fiscal/nfse" })} />}>
          <EstadoSemConexao15B aoTentar={() => void s.nota.refetch()} />
        </Tela>
      </div>
    );
  }
  if (erroDoDetalhe(s.nota)) {
    return (
      <div className="f15b">
        <Tela nome={`nfse-ver:${id}`} topo={<Topo titulo="NFS-e" aoVoltar={() => void s.nav({ to: "/fiscal/nfse" })} />}>
          <ErroCarregar q={s.nota} oque="a NFS-e" />
        </Tela>
      </div>
    );
  }
  const n = s.n;
  if (!n) {
    return (
      <div className="f15b">
        <Tela nome={`nfse-ver:${id}`} topo={<Topo titulo="NFS-e" aoVoltar={() => void s.nav({ to: "/fiscal/nfse" })} />}>
          <Empty title="NFS-e não encontrada" text="Ela pode ter sido excluída." action={<Link to="/fiscal/nfse" className="btn cel-bt">Voltar</Link>} />
        </Tela>
      </div>
    );
  }

  const t = n.totais;
  const tom = n.tomador;
  const producao = n.ambiente === 1;
  const sitInfo = STATUS_NFSE[n.status] ?? { nome: n.status, cor: "cinza" };

  // Ação principal única por estado no RodapeTarefa; todas as demais em «Mais ações».
  let principal: AcaoPrincipal | null = null;
  let secundaria: AcaoSecundaria | undefined;
  if (n.editavel && s.can("fiscal.nfse.emitir") && n.avisos.length === 0) {
    principal = {
      id: `emitir-nfse-${id}`,
      rotulo: "Emitir NFS-e",
      icone: Receipt,
      carregando: s.acoes.emitindo,
      rotuloCarregando: "Emitindo…",
      aoTocar: () => s.acoes.emitir(id, n.numero, producao, !!n.substitui, n.ambiente),
      testid: "emitir-nfse",
    };
    if (s.can("fiscal.nfse.editar")) {
      secundaria = { rotulo: "Editar", icone: PencilSimple, aoTocar: s.editar, testid: "editar-nfse" };
    }
  } else if (n.editavel && s.can("fiscal.nfse.editar")) {
    principal = {
      id: `editar-nfse-${id}`,
      rotulo: n.status === "reprovada" ? "Corrigir rascunho" : "Editar NFS-e",
      icone: PencilSimple,
      aoTocar: s.editar,
      testid: "editar-nfse",
    };
  } else if (n.pode_consultar && s.can("fiscal.nfse.emitir") && !(n.status === "aprovada" && n.chave && s.podeImp)) {
    principal = {
      id: `consultar-nfse-${id}`,
      rotulo: "Consultar na Sefin",
      icone: ArrowsClockwise,
      carregando: s.acoes.consultando,
      rotuloCarregando: "Consultando…",
      aoTocar: () => s.acoes.consultar(id, n.numero, n.ambiente),
      testid: "consultar-nfse",
    };
  } else if (n.chave && s.podeImp) {
    principal = {
      id: `imprimir-nfse-${id}`,
      rotulo: "Imprimir DANFSe",
      icone: Printer,
      aoTocar: () => void s.acoes.imprimir(id),
      testid: "imprimir-danfse",
    };
    if (n.status === "aprovada" && s.podeEnviar) {
      secundaria = { rotulo: "Enviar e-mail", icone: Envelope, aoTocar: () => s.acoes.abrirEmail(id, n.numero, tom?.email), testid: "enviar-email" };
    }
  }

  const outrasAcoes: AcaoDaFolha[] = [
    ...(s.can("fiscal.nfse.editar") && n.editavel ? [{ rotulo: "Editar NFS-e", icone: PencilSimple, aoTocar: s.editar }] : []),
    ...(s.can("fiscal.nfse.criar") ? [{ rotulo: "Duplicar NFS-e", icone: Copy, aoTocar: () => void s.acoes.duplicar(id) }] : []),
    ...(n.pode_substituir && s.can("fiscal.nfse.emitir") && s.can("fiscal.nfse.criar") ? [{ rotulo: "Substituir NFS-e", icone: ArrowsClockwise, aoTocar: () => s.acoes.abrirSubstituicao(id, n.numero_nfse || n.numero) }] : []),
    ...(n.pode_consultar && s.can("fiscal.nfse.emitir") && principal?.testid !== "consultar-nfse" ? [{ rotulo: "Consultar na Sefin", icone: ArrowsClockwise, aoTocar: () => void s.acoes.consultar(id, n.numero, n.ambiente) }] : []),
    ...(n.chave && s.podeImp ? [{ rotulo: "Imprimir DANFSe", icone: Printer, aoTocar: () => void s.acoes.imprimir(id) }] : []),
    ...((n.chave || n.status === "enviando") ? [{ rotulo: "Baixar XML", icone: DownloadSimple, aoTocar: () => void s.acoes.baixarXML(id) }] : []),
    ...(n.status === "aprovada" && s.podeEnviar ? [{ rotulo: "Enviar por e-mail", icone: Envelope, aoTocar: () => s.acoes.abrirEmail(id, n.numero, tom?.email) }] : []),
    ...(n.status === "aprovada" && s.podeEnviar ? [{ rotulo: "Enviar por WhatsApp", icone: WhatsappLogo, aoTocar: () => void s.acoes.enviarWhatsApp(id) }] : []),
    ...(n.pode_cancelar && s.can("fiscal.nfse.emitir") ? [{ rotulo: "Cancelar NFS-e", icone: Prohibit, perigo: true, aoTocar: () => s.acoes.abrirCancelamento(id, n.numero, n.ambiente) }] : []),
    ...(s.can("fiscal.nfse.excluir") && n.editavel ? [{ rotulo: "Excluir rascunho", icone: Trash, perigo: true, aoTocar: () => void s.acoes.excluir([id]).then((ok) => { if (ok) void s.nav({ to: "/fiscal/nfse" }); }) }] : []),
  ];

  const impostoLinha = (rotulo: string, v: string) => (
    <div key={rotulo}>
      <dt>{rotulo}</dt>
      <dd>{brl(v)}</dd>
    </div>
  );

  return (
    <div className="f15b">
      <Tela
        nome={`nfse-ver:${id}`}
        topo={
          <Topo
            titulo={`NFS-e nº ${n.numero}`}
            subtitulo={`RPS nº ${n.numero} · série ${n.serie} · ${sitInfo.nome}`}
            aoVoltar={() => void s.nav({ to: "/fiscal/nfse" })}
            acoes={outrasAcoes.length > 0 ? [{ rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setMaisAberto(true), abre: "dialog" }] : undefined}
          />
        }
        rodape={
          principal ? (
            <RodapeTarefa resumo={{ rotulo: "Total líquido", valor: brl(t.liquido) }} secundaria={secundaria} acao={principal} />
          ) : null
        }
      >
        {n.status === "reprovada" && n.motivo && (
          <div className="f15b-aviso" data-tom="perigo" data-testid="motivo-reprovacao">
            <div className="f15b-aviso-topo">
              <Warning aria-hidden="true" />
              <span>Nota reprovada pela Sefin</span>
            </div>
            <span>{n.motivo}</span>
            <span className="f15b-mudo">Corrija o rascunho e emita novamente.</span>
          </div>
        )}

        {n.simulada && (
          <div className="f15b-aviso" data-tom="info">
            <span>Esta NFS-e foi emitida pelo emissor <b>simulado</b>: não foi enviada à Sefin Nacional e não tem validade fiscal.</span>
          </div>
        )}

        {n.status === "enviando" && (
          <div className="f15b-aviso">
            <span>A nota foi enviada, mas a resposta da Sefin não foi recebida. Use <b>Consultar na Sefin</b> antes de enviar novamente.</span>
          </div>
        )}

        {n.substitui && (
          <div className="f15b-aviso" data-tom="info" data-testid="nota-substitui">
            <span>
              Esta nota substitui a{" "}
              <Link to="/fiscal/nfse/$id" params={{ id: n.substitui.id }}>
                NFS-e nº {n.substitui.numero_nfse || n.substitui.numero}
              </Link>
              {n.status !== "aprovada" && n.status !== "cancelada" && ": ela só é cancelada quando a Sefin autorizar esta."}
            </span>
          </div>
        )}

        {n.substituida_por && (
          <div className="f15b-aviso" data-testid="nota-substituida">
            <span>
              {n.substituida_por.status === "aprovada" || n.substituida_por.status === "cancelada" ? "Substituída pela " : "Substituição em andamento: "}
              <Link to="/fiscal/nfse/$id" params={{ id: n.substituida_por.id }}>
                {n.substituida_por.numero_nfse ? `NFS-e nº ${n.substituida_por.numero_nfse}` : `nota nº ${n.substituida_por.numero}`}
              </Link>
            </span>
          </div>
        )}

        {!!n.informativos?.length && (
          <div className="f15b-aviso" data-testid="informativos-nfse">
            <ul>{n.informativos.map((a) => <li key={a}>{a}</li>)}</ul>
          </div>
        )}

        {n.editavel && n.avisos.length > 0 && (
          <div className="f15b-aviso" data-testid="avisos-nfse">
            <div className="f15b-aviso-topo">
              <Warning aria-hidden="true" />
              <span>Antes de emitir</span>
            </div>
            <ul>{n.avisos.map((a, i) => <li key={i}>{a}</li>)}</ul>
          </div>
        )}

        {(n.status === "aprovada" || n.status === "cancelada") && (
          <div className="cel-cartao f15b-cartao">
            <LinkPublico tipo="nfse" id={id} pode={s.podeEnviar} mostrarLink />
          </div>
        )}

        <div className="cel-cartao f15b-cartao">
          <dl className="f15b-dl">
            <div className="f15b-destaque">
              <dt>Total líquido</dt>
              <dd>{brl(t.liquido)}</dd>
            </div>
            <div>
              <dt>Situação</dt>
              <dd>{sitInfo.nome}</dd>
            </div>
            {n.verificacao_xml && (
              <div>
                <dt>Assinatura do XML</dt>
                <dd><SeloAssinaturaXML verificacao={n.verificacao_xml} motivo nfse /></dd>
              </div>
            )}
            <div>
              <dt>Nº da NFS-e</dt>
              <dd className="f15b-mono">{n.numero_nfse || "—"}</dd>
            </div>
            <div>
              <dt>Tomador</dt>
              <dd>{tom?.nome || "Sem tomador identificado"}</dd>
            </div>
            {n.pedido_id && (
              <div>
                <dt>Venda</dt>
                <dd><Link to="/vendas/$id" params={{ id: n.pedido_id }}>#{n.pedido_numero}</Link></dd>
              </div>
            )}
            <div>
              <dt>Emissão</dt>
              <dd className="f15b-data">{dataHoraBR(n.emissao)}</dd>
            </div>
            <div>
              <dt>Loja</dt>
              <dd>{n.loja_nome}</dd>
            </div>
            <div>
              <dt>Ambiente</dt>
              <dd>{n.ambiente === 1 ? "Produção" : "Homologação"}</dd>
            </div>
            <div>
              <dt>Criada em</dt>
              <dd>{dataHoraBR(n.criado_em)} por {n.criado_por || "—"}</dd>
            </div>
            <div>
              <dt>Atualizada em</dt>
              <dd>{dataHoraBR(n.atualizado_em)}</dd>
            </div>
          </dl>
        </div>

        <div className="f15b-abas">
          <Tabs<AbaNotaServicoVer>
            className="cel-partes"
            value={s.aba}
            onChange={s.setAba}
            items={[
              { value: "servico", label: "Serviço" },
              { value: "tomador", label: "Tomador" },
              { value: "valores", label: "Valores" },
              { value: "retorno", label: "Retorno da Sefin" },
              { value: "envios", label: "Envios" },
              { value: "historico", label: "Histórico" },
            ]}
          />
        </div>

        <div className="cel-cartao f15b-cartao">
          {s.aba === "servico" && (
            <dl className="f15b-dl">
              <div><dt>Descrição</dt><dd style={{ whiteSpace: "pre-wrap" }}>{n.descricao || "—"}</dd></div>
              <div><dt>Natureza da operação</dt><dd>{nomeNatureza(n.natureza)}</dd></div>
              {n.tipo_imunidade != null && (
                <div><dt>Imunidade</dt><dd>{IMUNIDADES.find((i) => i.value === String(n.tipo_imunidade))?.label ?? n.tipo_imunidade}</dd></div>
              )}
              {n.processo_suspensao && (
                <div><dt>Processo da suspensão</dt><dd>{n.processo_suspensao}</dd></div>
              )}
              <div><dt>Código de tributação nacional</dt><dd className="f15b-mono">{n.codigo_tributacao || "—"}</dd></div>
              <div><dt>Código de tributação municipal</dt><dd className="f15b-mono">{n.codigo_municipal || "—"}</dd></div>
              <div><dt>Código NBS</dt><dd className="f15b-mono">{n.nbs || "—"}</dd></div>
              <div><dt>CNAE</dt><dd className="f15b-mono">{n.cnae || "—"}</dd></div>
              <div><dt>Município da incidência</dt><dd>{n.municipio_incidencia_nome || n.municipio_incidencia || "—"}</dd></div>
              <div><dt>Competência</dt><dd className="f15b-data">{dataBRd(n.competencia)}</dd></div>
              {n.obra && <div><dt>Obra</dt><dd data-testid="nota-obra">{resumoObra(n.obra)}</dd></div>}
              {n.informacoes && <div><dt>Informações complementares</dt><dd style={{ whiteSpace: "pre-wrap" }}>{n.informacoes}</dd></div>}
            </dl>
          )}

          {s.aba === "tomador" && (
            tom ? (
              <dl className="f15b-dl">
                <div><dt>Nome</dt><dd>{tom.nome}</dd></div>
                <div><dt>CPF/CNPJ</dt><dd className="f15b-mono">{formatDoc(tom.documento) || "—"}</dd></div>
                <div><dt>Inscrição municipal</dt><dd>{tom.im || "—"}</dd></div>
                <div><dt>Telefone</dt><dd>{tom.telefone || "—"}</dd></div>
                <div><dt>E-mail</dt><dd>{tom.email || "—"}</dd></div>
                <div>
                  <dt>Endereço</dt>
                  <dd>
                    {[tom.logradouro, tom.numero, tom.complemento, tom.bairro].filter(Boolean).join(", ") || "—"}
                    {" · "}
                    {[tom.cidade, tom.uf, tom.cep].filter(Boolean).join(" · ")}
                  </dd>
                </div>
              </dl>
            ) : (
              <p className="f15b-mudo">NFS-e sem tomador identificado.</p>
            )
          )}

          {s.aba === "valores" && (
            <dl className="f15b-dl">
              {impostoLinha("Valor dos serviços", t.servicos)}
              {impostoLinha("Deduções", t.deducoes)}
              {impostoLinha("Descontos", t.descontos)}
              {impostoLinha("Base de cálculo do ISS", t.base)}
              <div><dt>Alíquota do ISS</dt><dd>{n.aliquota_iss}%</dd></div>
              {impostoLinha(n.iss_retido ? "ISS (retido pelo tomador)" : "ISS", t.iss)}
              {impostoLinha("IR", t.ir)}
              {impostoLinha("CSLL", t.csll)}
              {impostoLinha("COFINS", t.cofins)}
              {impostoLinha("PIS", t.pis)}
              {impostoLinha("INSS", t.inss)}
              {impostoLinha("Total retido", t.retido)}
              <div className="f15b-destaque"><dt>Total líquido</dt><dd>{brl(t.liquido)}</dd></div>
              <div><dt>Descontar impostos do valor total</dt><dd>{n.descontar_impostos ? "Sim" : "Não"}</dd></div>
            </dl>
          )}

          {s.aba === "retorno" && (
            <dl className="f15b-dl">
              <div><dt>Chave de acesso</dt><dd className="f15b-mono">{n.chave || "Ainda não emitida"}</dd></div>
              <div><dt>Id da DPS</dt><dd className="f15b-mono">{n.id_dps || "—"}</dd></div>
              <div><dt>Número da NFS-e</dt><dd className="f15b-mono">{n.numero_nfse || "—"}</dd></div>
              <div><dt>Autorizada em</dt><dd>{n.autorizada_em ? dataHoraBR(n.autorizada_em) : "—"}</dd></div>
              {n.cancelada_em && (
                <>
                  <div><dt>Cancelada em</dt><dd>{dataHoraBR(n.cancelada_em)}</dd></div>
                  <div><dt>Justificativa</dt><dd>{n.motivo_cancelamento || "—"}</dd></div>
                </>
              )}
              <div><dt>Mensagem da Sefin</dt><dd>{n.motivo || "—"}</dd></div>
            </dl>
          )}

          {s.aba === "envios" && (
            estadoDaLista(s.envios, false) === "erro" ? (
              <ErroCarregar q={s.envios} oque="os envios" />
            ) : s.envios.isLoading ? (
              <EsqueletoLista linhas={3} />
            ) : (s.envios.data ?? []).length === 0 ? (
              <Empty title="Ainda não há envios" text="O histórico de mensagens enviadas desta NFS-e aparece aqui." />
            ) : (
              <ul className="timeline-v" data-testid="lista-envios">
                {(s.envios.data ?? []).map((e) => (
                  <li key={e.id}>
                    {e.status === "enviado" ? "E-mail enviado" : "Falha no envio"} para {e.destino}
                    {e.anexos.length > 0 && ` com ${e.anexos.join(" e ")}`}
                    {e.erro && `: ${e.erro}`}
                    <small>{dataHoraBR(e.criado_em)} · {e.ator_nome}</small>
                  </li>
                ))}
              </ul>
            )
          )}

          {s.aba === "historico" && (
            estadoDaLista(s.eventos, false) === "erro" ? (
              <ErroCarregar q={s.eventos} oque="o histórico" />
            ) : s.eventos.isLoading ? (
              <EsqueletoLista linhas={3} />
            ) : (
              <ul className="timeline-v">
                {(s.eventos.data ?? []).map((e) => (
                  <li key={e.id}>
                    {rotuloAcaoNotaServico(e.acao).texto}
                    <small>{dataHoraBR(e.criado_em)} · {e.ator_nome}</small>
                  </li>
                ))}
              </ul>
            )
          )}
        </div>
      </Tela>

      <FolhaDeAcoes aberta={maisAberto} onFechar={() => setMaisAberto(false)} acoes={outrasAcoes} />
      {s.acoes.node}
    </div>
  );
}
