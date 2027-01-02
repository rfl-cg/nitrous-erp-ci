// A nota no celular (CEL-15A, desenho `nota-erro`): o que aconteceu no alto, os dados, as seções recolhíveis, uma ação principal
// no pé conforme a situação e as demais em «Mais ações». Consultas, ações, janelas e permissões são as do computador (`../Notas`).
import { ArrowsClockwise, CheckCircle, Copy, DownloadSimple, Envelope, LinkSimple, PencilSimple, Printer, Prohibit, ShareNetwork, Trash, WhatsappLogo } from "@phosphor-icons/react";
import { Link, useRouter, useRouterState } from "@tanstack/react-router";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, dataHoraBR, avisoPopupBloqueado } from "../../../lib/format";
import { OQUE } from "../../../lib/nomes-apoio";
import { Ficha } from "../../../ui/celular/Ficha";
import { FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import "../../../ui/celular/lista.css";
import { ErroApoio, ErroOpcoes } from "../../../ui/ErroCarregar";
import { Button } from "../../../ui/ui";
import { AgendarRetorno } from "../../agenda/AgendarRetorno";
import { TarefasDaConta } from "../../agenda/TarefasDaConta";
import { dicaDuplicarDevolucao, fraseAmbiente, Selo, seloNota, type Modelo } from "../comum";
import { imprimirDanfe } from "../emissao";
import { FinanceiroNota } from "../FinanceiroNota";
import { acoesDaNota, AvisosDaNota, ConteudoDaAba, JanelasDaNota, semNota, useNotaVer, type Aba, type NotaAberta } from "../NotaVer";
import "./fiscal-celular.css";

export default function NotaCelular({ modelo, id }: { modelo: Modelo; id: string }) {
  const v = useNotaVer(modelo, id);
  const router = useRouter();
  const daLista = useRouterState({ select: (s) => !!s.location.state.daLista });
  const voltar = () => (daLista ? router.history.back() : void v.nav({ to: v.M.rota }));
  const antes = semNota(v);
  if (antes || !v.n) return <div className="fis-cel">{antes}</div>;
  return <Pagina v={{ ...v, ...acoesDaNota(v, v.n), n: v.n }} voltar={voltar} />;
}

const SECOES: readonly [Aba, string][] = [
  ["produtos", "Produtos"],
  ["destinatario", "Destinatário"],
  ["transporte", "Transporte"],
  ["detalhes", "Detalhes e resposta da Sefaz"],
  ["envios", "Envios"],
  ["historico", "Histórico"],
];

function Pagina({ v, voltar }: { v: NotaAberta; voltar: () => void }) {
  const { n, id, modelo, M, can, nav, toast, emissao, podeImp, podeEnviarEmail, baixando, emitida, emitindo } = v;
  const k = `nota:${modelo}:${id}:`;
  const [folha, setFolha] = useEstadoDaTela<"" | "compartilhar">(`${k}folha`, "");
  const [abertas, setAbertas] = useEstadoDaTela<Aba[]>(`${k}secoes`, ["produtos"]);
  // o envio à Sefaz pergunta antes e não sai duas vezes, nem com o aparelho girando no meio
  const { executar: emitir, ocupado } = useAcaoUnicaDaTela(`${k}emissao`, v.emitir);
  const emitirComPergunta = async () => {
    const reenvio = n.status === "rejeitada" || n.emissao_incerta;
    if (!(await v.confirm(reenvio ? "Reenviar a nota à Sefaz?" : "Emitir a nota?", `${fraseAmbiente(n.ambiente)} A nota é assinada e enviada à Sefaz.`, reenvio ? "Reenviar à Sefaz" : "Emitir nota", false, "Cancelar", true))) return;
    await emitir();
  };
  const enviando = emitindo || n.transmitindo || ocupado;
  const emite = n.editavel && can("fiscal.notas.emitir");
  const edita = can("fiscal.notas.editar");
  const vinculada = Boolean(n.devolucao_venda_id || n.devolucao_compra_id);
  // «Corrigir a nota» confere e marca também o campo da rejeição da Sefaz (`NotaForm`)
  const abrirEdicao = (corrigir?: boolean) => void nav({ to: `${M.rota}/$id/editar`, params: { id }, search: (corrigir ? { conferir: 1, rejeicao: 1 } : {}) as never });

  const acao = emite
    ? { rotulo: n.status === "rejeitada" ? "Reenviar à Sefaz" : "Emitir nota", aoTocar: emitirComPergunta, carregando: enviando, rotuloCarregando: "Enviando à Sefaz…", testid: "emitir-nota" }
    : emitida
      ? { rotulo: "Compartilhar", icone: ShareNetwork, aoTocar: () => setFolha("compartilhar"), testid: "compartilhar-nota" }
      : undefined;
  const editarNoPe = !!acao && n.editavel && edita;

  const itens: (AcaoDaFolha | false)[] = [
    emite && { rotulo: "Conferir antes de emitir", icone: CheckCircle, testid: "conferir-nota", aoTocar: () => emissao.conferir(id) },
    edita && !editarNoPe && { rotulo: `Editar ${M.nome}`, icone: PencilSimple, testid: "editar-nota", aoTocar: v.editar },
    can("fiscal.notas.criar") && { rotulo: `Duplicar ${M.nome}`, icone: Copy, desabilitada: vinculada, motivo: vinculada ? dicaDuplicarDevolucao : undefined, aoTocar: () => void v.duplicar() },
    !!n.chave && { rotulo: "Consultar na SEFAZ", icone: ArrowsClockwise, testid: "consultar-sefaz", aoTocar: () => void emissao.consultar(id) },
    !!n.divergencia && can("fiscal.notas.emitir") && { rotulo: "Conciliar chave", icone: ArrowsClockwise, testid: "menu-conciliar", aoTocar: v.abrirConciliar },
    n.status === "autorizada" && can("fiscal.notas.cancelar") && { rotulo: `Cancelar ${M.nome}`, icone: Prohibit, testid: "cancelar-nota", desabilitada: !n.cancelavel, aoTocar: () => v.setCancelando(true) },
    n.status === "autorizada" && !n.cancelavel && !!n.regularizavel && can("fiscal.notas.criar") && { rotulo: "Regularizar estoque", icone: Prohibit, testid: "regularizar-nota", aoTocar: () => v.setRegularizando(true) },
    !!v.podeSubstituir && can("fiscal.notas.cancelar") && { rotulo: "Cancelar por substituição", icone: Prohibit, testid: "cancelar-por-substituicao", aoTocar: () => v.setSubstituindo(true) },
    modelo === 55 && n.status === "autorizada" && can("fiscal.notas.emitir") && { rotulo: "Carta de correção", icone: Envelope, testid: "carta-correcao", desabilitada: !n.corrigivel, aoTocar: () => v.setCorrigindo(true) },
    n.status === "autorizada" && (v.vinculoLigado || v.temVinculo) && can("fiscal.notas.emitir") && { rotulo: "Vínculo de pagamento", icone: LinkSimple, testid: "vinculo-pagamento", aoTocar: () => v.setVinculando(true) },
    !emitida && { rotulo: "Compartilhar", icone: ShareNetwork, testid: "compartilhar-nota", aoTocar: () => setFolha("compartilhar") },
    can("fiscal.notas.excluir") && n.editavel && { rotulo: "Excluir rascunho", icone: Trash, perigo: true, aoTocar: () => void v.excluir() },
  ];
  const compartilhar: (AcaoDaFolha | false)[] = [
    podeEnviarEmail && { rotulo: "Por e-mail", icone: Envelope, testid: "enviar-email", desabilitada: !emitida, aoTocar: () => v.setEnviando(true) },
    { rotulo: "Por WhatsApp", icone: WhatsappLogo, desabilitada: !emitida, aoTocar: v.whatsapp },
    { rotulo: "Copiar link do DANFE", icone: LinkSimple, testid: "copiar-link", desabilitada: !emitida, aoTocar: v.copiarLink },
    podeImp && { rotulo: "Imprimir DANFE", icone: Printer, testid: "imprimir-danfe", aoTocar: () => imprimirDanfe(modelo, [id], avisoPopupBloqueado(toast)) },
    podeImp && { rotulo: "Baixar PDF", icone: DownloadSimple, desabilitada: baixando, aoTocar: () => void v.baixarPDF() },
    { rotulo: "Baixar XML", icone: DownloadSimple, desabilitada: n.editavel || baixando, aoTocar: () => void v.baixarXML() },
  ];
  const validas = (l: (AcaoDaFolha | false)[]) => l.filter((x): x is AcaoDaFolha => !!x);
  const situacao = n.forma_emissao === 9 && n.status === "rascunho" ? { nome: "Em contingência", cor: "amarelo" } : seloNota(n);
  // o que o aviso de rejeição manda corrigir abre no formulário, já com a conferência marcando os campos
  const corrigir = n.editavel && edita ? (
    <Button type="button" className="cel-bt alto" onClick={() => abrirEdicao(true)} data-testid="corrigir-nota">
      <PencilSimple aria-hidden="true" />
      Corrigir a nota
    </Button>
  ) : undefined;

  return (
    <div className="fis-cel fis-cel-nota" data-testid="nota-celular">
      <Ficha
        nome={`nota:${modelo}:${id}`}
        titulo={`${M.nome} nº ${n.numero}`}
        subtitulo={`${n.destinatario?.nome || "Consumidor não identificado"} · ${brl(n.totais.total)}`}
        aoVoltar={voltar}
        acao={acao}
        secundaria={editarNoPe ? { rotulo: "Editar", testid: "editar-nota", aoTocar: () => abrirEdicao() } : undefined} // sem ícone: em 360 px «Mais ações» fica na mesma linha
        outrasAcoes={validas(itens)}
        testidOutras="menu-editar"
      >
        <AvisosDaNota v={{ ...v, emitir: emitirComPergunta, emitindo: enviando }} corrigir={corrigir} />
        <p className="fis-cel-selos" data-testid="situacao-nota">
          <Selo s={situacao} />
          {n.simulado && <span className="pill-t">simulação</span>}
          {n.servidor_reserva && <span className="pill-t">{n.servidor_reserva.autorizador}</span>}
        </p>
        <dl className="cel-cartao cel-dados">
          <div>
            <dt>Total</dt>
            <dd className="num">{brl(n.totais.total)}</dd>
          </div>
          <div>
            <dt>Emissão</dt>
            <dd>{dataHoraBR(n.emissao)}</dd>
          </div>
          <div>
            <dt>Série</dt>
            <dd>{n.serie}</dd>
          </div>
          {n.devolucao_venda_id && can("vendas.devolucoes.ver") && (
            <div>
              <dt>Origem</dt>
              <dd>
                <Link className="fis-cel-link" to="/vendas/devolucoes" search={{ devolucao: n.devolucao_venda_id } as never}>Ver devolução de venda</Link>
              </dd>
            </div>
          )}
          {n.compra_da_devolucao_id && can("estoque.compras.ver") && (
            <div>
              <dt>Origem</dt>
              <dd>
                <Link className="fis-cel-link" to="/estoque/compras-produtos" search={{ compra: n.compra_da_devolucao_id, devolucao: n.devolucao_compra_id } as never}>Ver devolução ao fornecedor</Link>
              </dd>
            </div>
          )}
          {n.pedido_id && (
            <div>
              <dt>Venda</dt>
              <dd>
                <Link className="fis-cel-link" to="/vendas/$id" params={{ id: n.pedido_id }}>#{n.pedido_numero}</Link>
              </dd>
            </div>
          )}
          <div>
            <dt>Operação</dt>
            <dd>{n.tipo_operacao === 1 ? "Saída" : "Entrada"}</dd>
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
            <dd>
              {dataHoraBR(n.criado_em)} por {n.criado_por || "—"}
            </dd>
          </div>
          <div>
            <dt>Atualizada em</dt>
            <dd>{dataHoraBR(n.atualizado_em)}</dd>
          </div>
        </dl>
        {n.status === "autorizada" && !v.vinculoLigado && can("fiscal.notas.emitir") && <ErroApoio consultas={[[v.configFiscal, OQUE.configFiscal], [v.vinculosNota, OQUE.vinculosPagamento]]} />}
        {v.dentroPrazoSubstituicao && !n.contingencia_substituta_id && can("fiscal.notas.cancelar") && <ErroOpcoes q={v.candidatas} oque="as notas substitutas" />}
        {SECOES.map(([aba, titulo]) => (
          <Recolhivel
            key={aba}
            classe={`fis-cel-secao fis-cel-${aba}`}
            titulo={aba === "produtos" ? `Produtos (${n.itens.length})` : titulo}
            aberta={abertas.includes(aba)}
            aoAlternar={(aberta) => setAbertas((l) => (aberta ? (l.includes(aba) ? l : [...l, aba]) : l.filter((x) => x !== aba)))}
          >
            <ConteudoDaAba v={v} aba={aba} />
          </Recolhivel>
        ))}
        <div className="fis-cel-relacionados">
          <FinanceiroNota modelo={modelo} id={id} />
          <AgendarRetorno tipo="tarefa" origemTipo="nota" origemId={id} className="btn ghost" titulo={`Tarefa sobre a ${M.nome} nº ${n.numero}`} />
        </div>
        <TarefasDaConta origemTipo="nota" origemId={id} />
      </Ficha>
      <FolhaDeAcoes aberta={folha === "compartilhar"} titulo="Compartilhar" onFechar={() => setFolha("")} acoes={validas(compartilhar)} />
      <JanelasDaNota v={v} />
    </div>
  );
}
