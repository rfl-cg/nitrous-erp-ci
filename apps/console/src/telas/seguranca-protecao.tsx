import { useEffect, useState } from "react";
import { get, post, put } from "../api";
import { data, dataHora, num } from "../format";
import type { EmpresasPagina, PreviaBloqueio, Protecao } from "../tipos";
import { Card, Chip, Estado, Vazio, useCarga, useToast } from "../ui";
import { ModalMotivo } from "./motivo";
import { CartaoPrazos } from "./prazos";
import { Campo, ModalForm, Texto, useFocoDepois } from "./planos-form";
import "./seguranca.css";

// CD-45: o que o dono pode fazer na hora de um incidente. Nada tem efeito até ser confirmado com motivo.

type Janela = { qual: "emergencia" } | { qual: "bloquear" } | { qual: "sessoes" } | { qual: "desbloquear"; id: string; endereco: string };

// A mesma lista no cartão e na confirmação: o que a somente leitura suspende e o que continua registrando.
const SUSPENDE = [
  "Registros feitos pelas telas das empresas e pelo aplicativo do vendedor (o aplicativo guarda os envios no aparelho e os envia depois).",
  "Gravações por chaves de API e agentes.",
  "Respostas automáticas no WhatsApp: as mensagens recebidas durante a emergência não são respondidas depois.",
];
const CONTINUA = [
  "Rotinas agendadas e pedidos importados de marketplaces.",
  "Links públicos, como a aprovação de orçamento e a confirmação do fornecedor.",
  "Avisos de pagamento e arquivos XML recebidos por e-mail.",
  "Consultas, login, revogação de acessos e este console.",
];

function Efeitos() {
  return (
    <div className="seg-efeitos">
      {([["Fica suspenso", SUSPENDE], ["Continua em funcionamento", CONTINUA]] as const).map(([titulo, itens]) => (
        <section key={titulo}>
          <h3>{titulo}</h3>
          <ul>{itens.map((i) => <li key={i}>{i}</li>)}</ul>
        </section>
      ))}
    </div>
  );
}

export function ProtecaoSeguranca() {
  const c = useCarga(() => get<Protecao>("/plataforma/protecao"), [], 120_000);
  const [janela, setJanela] = useState<Janela | null>(null);
  const toast = useToast();
  const focar = useFocoDepois();
  const feito = (msg: string, foco: string) => { setJanela(null); toast(msg); c.recarregar(); focar(foco); };
  return (
    <>
      <div className="grid">
        <Estado c={c} linhas={4}>{(p) => (
          <>
            <Card classe="s12 seg-card" titulo="Somente leitura de emergência" sub="todas as empresas"
              acao={<button id="btn-emergencia" className={`btn sm ${p.somente_leitura.ligada ? "primary" : "danger"}`} onClick={() => setJanela({ qual: "emergencia" })}>
                {p.somente_leitura.ligada ? "Desativar somente leitura" : "Ativar somente leitura"}</button>}>
              <p><Chip tom={p.somente_leitura.ligada ? "bad" : "ok"}>{p.somente_leitura.ligada ? "Ativada" : "Desativada"}</Chip></p>
              <p className="hint">{p.somente_leitura.ligada
                ? `Desde ${dataHora(p.somente_leitura.desde)}. Motivo: ${p.somente_leitura.motivo}`
                : "Quando ativada, as empresas e os agentes deixam de gravar. A alteração vale em até 20 segundos."}</p>
              <Efeitos />
            </Card>
            <Card classe="s7 seg-card" titulo="Endereços bloqueados" sub={`seu endereço atual: ${p.endereco_atual || "não identificado"}`} plano
              acao={<button id="btn-bloquear" className="btn sm primary" onClick={() => setJanela({ qual: "bloquear" })}>Bloquear endereço</button>}>
              {p.bloqueio_desligado ? <div className="form-err seg-aviso" role="status">O bloqueio está desativado por uma configuração do servidor. Os endereços cadastrados não são recusados.</div> : null}
              {p.bloqueios.length === 0 ? (
                <div style={{ padding: "0 16px 16px" }}><Vazio titulo="Nenhum endereço bloqueado" texto="Todos os endereços acessam o sistema." /></div>
              ) : (
                <ul className="list" aria-label="Endereços bloqueados">{p.bloqueios.map((b) => (
                  <li className="li seg-linha" key={b.id}>
                    <div className="mid"><b className="mono">{b.endereco}</b><span>{b.motivo} · desde {data(b.criado_em)} · {b.expira_em ? `até ${dataHora(b.expira_em)}` : "sem prazo"}</span></div>
                    <div className="seg-acoes"><button className="btn sm" aria-label={`Remover bloqueio de ${b.endereco}`} onClick={() => setJanela({ qual: "desbloquear", id: b.id, endereco: b.endereco })}>Remover bloqueio</button></div>
                  </li>
                ))}</ul>
              )}
            </Card>
            <Card classe="s5 seg-card" titulo="Sessões de acesso" acao={<button id="btn-sessoes" className="btn sm danger" onClick={() => setJanela({ qual: "sessoes" })}>Encerrar sessões</button>}>
              <p className="hint">Encerra o acesso aberto de um usuário ou de todos os usuários de uma empresa; será necessário entrar novamente. A sua sessão nunca é encerrada. Chaves de API e aplicativos conectados não são afetados.</p>
            </Card>
            {janela?.qual === "emergencia" ? (
              <ModalMotivo id="emergencia" titulo={p.somente_leitura.ligada ? "Desativar somente leitura" : "Ativar somente leitura"} botao={p.somente_leitura.ligada ? "Desativar somente leitura" : "Ativar somente leitura"}
                perigo={!p.somente_leitura.ligada}
                texto={p.somente_leitura.ligada ? "As empresas voltam a registrar operações em até 20 segundos." : "As empresas deixam de registrar operações em até 20 segundos."}
                campos={p.somente_leitura.ligada ? undefined : <Efeitos />}
                aoConfirmar={async (motivo) => {
                  await put("/plataforma/protecao/somente-leitura", { ligada: !p.somente_leitura.ligada, motivo });
                  feito(p.somente_leitura.ligada ? "Somente leitura desativada." : "Somente leitura ativada.", "btn-emergencia");
                }} fechar={() => setJanela(null)} />
            ) : null}
          </>
        )}</Estado>
      </div>
      <div className="grid"><CartaoPrazos tipo="chave" /></div>
      {janela?.qual === "bloquear" ? <FormBloqueio fechar={() => setJanela(null)} feito={() => feito("Endereço bloqueado.", "btn-bloquear")} /> : null}
      {janela?.qual === "sessoes" ? <FormSessoes fechar={() => setJanela(null)} feito={(n) => feito(n === 1 ? "1 sessão encerrada." : `${num(n)} sessões encerradas.`, "btn-sessoes")} /> : null}
      {janela?.qual === "desbloquear" ? (
        <ModalMotivo id="desbloquear" titulo="Remover bloqueio" botao="Remover bloqueio" texto={`O endereço ${janela.endereco} volta a acessar o sistema em até 20 segundos.`}
          aoConfirmar={async (motivo) => { await post(`/plataforma/protecao/bloqueios/${janela.id}/remover`, { motivo }); feito("Bloqueio removido.", "btn-bloquear"); }} fechar={() => setJanela(null)} />
      ) : null}
    </>
  );
}

function FormBloqueio({ fechar, feito }: { fechar: () => void; feito: () => void }) {
  const [endereco, setEndereco] = useState("");
  const [dias, setDias] = useState("1");
  return (
    <ModalForm id="bloquear" titulo="Bloquear endereço" botao="Bloquear endereço" perigo fechar={fechar}
      texto="Em até 20 segundos o endereço deixa de acessar o sistema, inclusive a tela de entrada, os agentes e os avisos de pagamento e de e-mail enviados por ele."
      enviar={async (motivo) => { await post("/plataforma/protecao/bloqueios", { endereco, dias: Number(dias), motivo }); feito(); }}>
      {(erros) => (
        <>
          <Texto nome="endereco" rotulo="Endereço IP ou rede" erros={erros} valor={endereco} mudar={setEndereco} maxLength={60} placeholder="203.0.113.7" autoCapitalize="none" spellCheck={false} data-foco />
          <Alcance endereco={endereco} />
          <Campo nome="dias" rotulo="Duração" erros={erros}>
            {(p) => <select className="sel" value={dias} onChange={(e) => setDias(e.target.value)} {...p}><option value="1">1 dia</option><option value="7">7 dias</option><option value="30">30 dias</option><option value="0">Sem prazo</option></select>}
          </Campo>
        </>
      )}
    </ModalForm>
  );
}

/** Quem a rede alcançaria, antes de confirmar. Endereço incompleto ou recusado: nada aparece (a recusa vem no envio). */
function Alcance({ endereco }: { endereco: string }) {
  const [previa, setPrevia] = useState<PreviaBloqueio | null>(null);
  useEffect(() => {
    let vale = true;
    setPrevia(null);
    const alvo = endereco.trim();
    if (!alvo) return;
    const espera = setTimeout(() => {
      // sem prévia a janela segue igual: o servidor confere a rede de novo no envio
      void get<PreviaBloqueio>(`/plataforma/protecao/bloqueios/previa?endereco=${encodeURIComponent(alvo)}`).then((p) => vale && setPrevia(p), () => undefined);
    }, 400);
    return () => {
      vale = false;
      clearTimeout(espera);
    };
  }, [endereco]);
  return (
    <p className="hint pl-cheio seg-alcance" role="status">
      {!previa ? "" : previa.sessoes === 0 ? "Nenhuma sessão ativa nesta faixa de endereços."
        : `${previa.sessoes === 1 ? "1 sessão ativa" : `${num(previa.sessoes)} sessões ativas`} nesta faixa de endereços. Empresas: ${previa.empresas.join(", ")}.`}
    </p>
  );
}

function FormSessoes({ fechar, feito }: { fechar: () => void; feito: (sessoes: number) => void }) {
  const [alvo, setAlvo] = useState<"email" | "empresa">("email");
  const [email, setEmail] = useState("");
  const [empresa, setEmpresa] = useState("");
  const empresas = useCarga(() => get<EmpresasPagina>("/plataforma/empresas?por_pagina=200&ordem=nome"), []);
  return (
    <ModalForm id="sessoes" titulo="Encerrar sessões" botao="Encerrar sessões" perigo fechar={fechar}
      enviar={async (motivo) => {
        const r = await post<{ sessoes: number }>("/plataforma/protecao/sessoes/encerrar", alvo === "email" ? { email, motivo } : { empresa_id: empresa, motivo });
        feito(r.sessoes);
      }}>
      {(erros) => (
        <>
          <Campo nome="alvo" rotulo="Encerrar as sessões de" erros={erros} inteiro>
            {(p) => <select className="sel" value={alvo} onChange={(e) => setAlvo(e.target.value as "email" | "empresa")} {...p}><option value="email">Um usuário</option><option value="empresa">Todos os usuários de uma empresa</option></select>}
          </Campo>
          {alvo === "email" ? (
            <Texto nome="email" rotulo="E-mail do usuário" erros={erros} valor={email} mudar={setEmail} type="email" maxLength={254} inteiro autoCapitalize="none" spellCheck={false} data-foco />
          ) : (
            <Campo nome="empresa_id" rotulo="Empresa" erros={erros} inteiro dica={empresas.erro ? "Não foi possível carregar as empresas. Feche a janela e tente novamente." : undefined}>
              {(p) => <select className="sel" value={empresa} onChange={(e) => setEmpresa(e.target.value)} {...p}><option value="">Selecione a empresa</option>{empresas.dados?.itens.map((e) => <option key={e.id} value={e.id}>{e.nome}</option>)}</select>}
            </Campo>
          )}
        </>
      )}
    </ModalForm>
  );
}
