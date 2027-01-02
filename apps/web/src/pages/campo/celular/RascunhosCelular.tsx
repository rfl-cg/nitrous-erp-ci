// «Pedidos» do vendedor no celular (CEL-06b, desenho `docs/modulos/celular-erp/pedidos.webp`): uma lista só, com os pedidos com envio
// pendente (guardados no aparelho) no alto e, abaixo, o que já está no sistema, por dia. Estado, regras e ações são os de
// `rascunhos-hooks`, os mesmos do computador e do tablet (`Rascunhos.tsx`); o aparelho, as chaves e a fila não mudam.
import { CheckCircle, Clock, ClipboardText, ClockCountdown, PencilSimple, ShareNetwork, WarningCircle, type Icon } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { brl, horaBR, plural } from "../../../lib/format";
import { diaISO, rotuloDia } from "../../../lib/datas";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { Linha, type Tom } from "../../../ui/celular/Linha";
import { BuscaCelular } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Secao } from "../../../ui/celular/Secao";
import { Microfone } from "../../../ui/Microfone";
import { Empty, Spinner } from "../../../ui/ui";
import { assinaturaAlterada, assinaturaValida, hashDocumento } from "../assinatura";
import { AssinaturaSheet } from "../AssinaturaSheet";
import { palavrasDe } from "../busca";
import { FolhaAssinado } from "../Fecho";
import type { RascunhoCampo } from "../carrinho";
import { FILTROS_RASCUNHO, rotuloEstado, textoDias, totalDe, validade } from "../guardados";
import { pagamentoCurto } from "../passos";
import { AlertasDosGuardados, AssinaturasARefazer, BarraDeEnvio, EnviosAConferir, FolhaRascunho, nItens, PedidoEmAndamento, useNoSistema, usePedidosDoVendedor, type ItemSistema } from "../rascunhos-hooks";
import "../rascunhos.css";
import "./rascunhos-celular.css";

type Quais = "todos" | "pendentes" | "aprovacao";
type Pedidos = ReturnType<typeof usePedidosDoVendedor>;

const TOM: Record<ReturnType<typeof rotuloEstado>["tom"], { tom: Tom; icone: Icon }> = {
  ok: { tom: "sucesso", icone: CheckCircle },
  aviso: { tom: "aviso", icone: ClockCountdown },
  erro: { tom: "perigo", icone: WarningCircle },
  neutro: { tom: "neutro", icone: PencilSimple },
};

/** O dia do cliente aparece junto da hora só quando não é hoje. */
const quando = (iso: string) => {
  const dia = rotuloDia(diaISO(iso, null));
  return dia === "Hoje" ? horaBR(iso) : `${dia}, ${horaBR(iso)}`;
};

function Pendente({ r, p }: { r: RascunhoCampo; p: Pedidos }) {
  const e = rotuloEstado(r);
  const v = validade(r);
  const nome = r.cliente?.nome ?? "cliente não selecionado";
  const escolhendo = !!p.marcados;
  return (
    <Linha
      testid="campo-rascunho"
      dados={{ "data-estado": r.estado }}
      titulo={r.cliente?.nome ?? "Sem cliente"}
      rotulo={`${escolhendo ? "Selecionar" : "Abrir"} rascunho de ${nome}`}
      aoTocar={() => p.setAberto(r.id)}
      abreDialogo
      selecao={p.marcados ? { marcada: p.marcados.has(r.id) && r.estado === "pronto", desabilitada: r.estado !== "pronto", alternar: () => p.marcar(r.id) } : undefined}
      valor={brl(totalDe(r))}
      situacao={{ texto: e.texto, ...TOM[e.tom], testid: "campo-rascunho-estado" }}
      secundaria={
        <>
          <span>{nItens(r.linhas.length)}{v.aviso && !v.vencido ? ` · expira em até ${textoDias(v.dias ?? 0)}` : ""}</span>
          <span data-testid="campo-rascunho-pagamento">{pagamentoCurto(r.pagamento)} · <span className="num">{quando(r.mexido_em)}</span></span>
          {assinaturaValida(r) && <span className="ok" data-testid="campo-rascunho-assinado">Assinado{r.assinatura?.lat != null ? " · localização registrada" : ""}</span>}
          {assinaturaAlterada(r) && <span className="aviso" data-testid="campo-rascunho-alterado">Documento alterado: assinar novamente</span>}
          {r.estado === "precisa_revisao" && r.erros?.length ? <span className="erro">{r.erros.length === 1 ? r.erros[0] : `${r.erros.length} pontos para conferir`}</span> : null}
        </>
      }
      acao={
        !escolhendo && r.estado === "pronto" ? (
          <button type="button" className="btn primary" disabled={!p.online} onClick={() => void p.enviar(r)} data-testid="campo-rascunho-enviar">
            {p.online ? "Enviar" : "Aguardando conexão"}
          </button>
        ) : undefined
      }
    />
  );
}

function NoSistema({ i, copiar }: { i: ItemSistema; copiar: () => void }) {
  const documento = i.documento === "venda" ? "Venda" : "Orçamento";
  return (
    <Linha
      testid="campo-no-sistema"
      titulo={i.cliente || `${documento} nº ${i.numero}`}
      valor={brl(i.total)}
      situacao={i.situacao ? { texto: i.situacao, tom: i.aviso || i.aguardando ? "aviso" : "neutro", icone: i.aguardando ? Clock : undefined } : undefined}
      secundaria={
        <>
          <span>{documento} nº {i.numero}</span>
          {i.aviso && <span className="aviso">{i.aviso}</span>}
        </>
      }
      // esperando aprovação ou sem ela não vai ao cliente, como no cartão «Pedido enviado»
      acao={
        i.semCopia ? undefined : (
          <button type="button" className="btn" aria-label={`Enviar cópia ${i.documento === "venda" ? "da venda" : "do orçamento"} ${i.numero} ao cliente`} onClick={copiar} data-testid="campo-copia-cliente">
            <ShareNetwork className="ic" aria-hidden="true" />Cópia
          </button>
        )
      }
    />
  );
}

export default function RascunhosCelular() {
  const p = usePedidosDoVendedor({ juntas: true });
  const [quais, setQuais] = useEstadoDaTela<Quais>("rasc:quais", "todos");
  const s = useNoSistema(p.funcionarioId && !p.erroSistema ? p.noSistema.data?.items : undefined, p.enviados);
  const palavras = palavrasDe(p.busca);
  const casaNome = (nome: string) => palavras.every((palavra) => palavrasDe(nome).some((n) => n.startsWith(palavra)));
  const pendentes = quais === "aprovacao" ? [] : p.visiveis;
  // sem nada guardado não há pílulas de filtro na tela: o filtro marcado antes não pode continuar valendo
  const filtro = p.rascunhos.length ? p.filtro : "todos";
  // os filtros são dos guardados no aparelho: com um deles marcado, os enviados saem da lista
  const doSistema = quais === "pendentes" || filtro !== "todos" ? [] : s.lista.filter((i) => casaNome(i.cliente) && (quais !== "aprovacao" || i.aguardando));
  const dias = new Map<string, ItemSistema[]>();
  for (const i of doSistema) dias.set(i.data.slice(0, 10), [...(dias.get(i.data.slice(0, 10)) ?? []), i]);
  const nada = p.carregado && !p.buscandoSistema && !p.rascunhos.length && !s.lista.length && !s.conflitos.length && !s.aConferir.length;
  const filtrando = filtro !== "todos";

  return (
    <div className={`cel cp-pg cp-rasc cp-rasc-cel ${!p.online && p.fila.total > 0 ? "sem-sinal" : ""}`} data-testid="campo-rascunhos">
      {!nada && (
        <>
          <BuscaCelular rotulo="Buscar cliente" valor={p.busca} aoMudar={p.setBusca} ditado={<Microfone aoTexto={p.setBusca} />} aoFiltrar={p.rascunhos.length ? () => p.setVendoFiltros((v) => !v) : undefined} filtrosAtivos={filtrando ? 1 : 0} filtrosAbertos={p.vendoFiltros || filtrando} testidFiltrar="campo-rascunho-filtros" />
          {p.rascunhos.length > 0 && (p.vendoFiltros || filtrando) && <Pilulas rotulo="Filtros dos rascunhos" opcoes={FILTROS_RASCUNHO.map(([valor, rotulo]) => ({ valor, rotulo }))} valor={p.filtro} aoEscolher={p.setFiltro} />}
          <Pilulas<Quais>
            rotulo="Situação dos pedidos"
            valor={quais}
            aoEscolher={(q) => {
              setQuais(q);
              p.setMarcados(null);
            }}
            opcoes={[
              { valor: "todos", rotulo: "Todos" },
              { valor: "pendentes", rotulo: "Envio pendente", quantidade: p.rascunhos.length, testid: "campo-quais-pendentes" },
              { valor: "aprovacao", rotulo: "Em aprovação", quantidade: s.lista.filter((i) => i.aguardando).length },
            ]}
          />
        </>
      )}

      {p.oCartao}
      <EnviosAConferir aConferir={s.aConferir} />
      <AssinaturasARefazer conflitos={s.conflitos} onRefazer={(r) => void s.abrirRefazer(r)} />

      <PedidoEmAndamento p={p} />
      <AlertasDosGuardados resumo={p.resumo} />
      {/* fora da lista: a busca ou a pílula que esconde os guardados não esconde as ações deles */}
      {p.carregado && (
        <BarraDeEnvio
          p={p}
          botao={
            <button type="button" className="btn ghost" onClick={() => p.setMarcados(p.marcados ? null : new Set())} data-testid="campo-selecionar">
              {p.marcados ? "Cancelar" : "Selecionar"}
            </button>
          }
        />
      )}

      {!p.carregado ? (
        <div className="cp-centro"><Spinner /></div>
      ) : (
        pendentes.length > 0 && (
          <Secao titulo="Pedidos com envio pendente">
            <ul className="cel-cartao cel-lista" aria-label="Pedidos com envio pendente">
              {pendentes.map((r) => <Pendente key={r.id} r={r} p={p} />)}
            </ul>
          </Secao>
        )
      )}

      {!p.buscandoSistema && s.lista.length > 0 && (
        <p className="cp-nota" data-testid="campo-total-sistema">{s.lista.length} {plural(s.lista.length, "pedido", "pedidos")} no sistema</p>
      )}
      {[...dias].map(([dia, itens]) => (
        <Secao key={dia} titulo={rotuloDia(dia)}>
          <ul className="cel-cartao cel-lista" aria-label={`Pedidos no sistema: ${rotuloDia(dia)}`}>
            {itens.map((i) => <NoSistema key={i.id} i={i} copiar={() => s.mandarCopia(i.id, p.enviados.find((r) => r.pedido_id === i.id)?.cliente?.telefone, i.documento)} />)}
          </ul>
        </Secao>
      ))}

      {p.buscandoSistema && quais !== "pendentes" && <EsqueletoLista linhas={2} />}
      {p.erroSistema && <p className="cp-nota" role="status">Não foi possível consultar o sistema agora.</p>}
      {nada ? (
        <Empty icon={<ClipboardText className="ic" />} title="Nenhum pedido" text="Os pedidos salvos neste aparelho e os enviados ao sistema aparecem aqui." action={<Link className="btn primary" to="/campo">Abrir o catálogo</Link>} />
      ) : (
        p.carregado && !p.buscandoSistema && !pendentes.length && !doSistema.length && (
          <p className="cp-nota" data-testid="campo-rascunho-sem-resultado">Nenhum pedido com essa busca ou filtro.</p>
        )
      )}

      <FolhaRascunho r={p.sheet} online={p.online} {...p.daFolha} />
      <FolhaAssinado r={p.doAssinado} online={p.online} enviando={p.enviandoAssinado} onEnviar={p.enviarAssinado} onFechar={p.fecharAssinado} />
      <AssinaturaSheet aberto={!!s.refazer} onFechar={() => s.setRefazer(null)} cliente={s.refazer?.cliente ?? ""} total={s.refazer?.total ?? 0} hash={s.refazer ? hashDocumento(s.refazer.r) : ""} fotoAnterior={s.refazer && s.refazer.clienteId === s.refazer.r.cliente?.id ? s.refazer.r.assinatura?.foto : undefined} onConfirmar={s.gravarDeNovo} />
      {p.node}
    </div>
  );
}
