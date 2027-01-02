import { useState } from "react";
import { get, post, put } from "../api";
import { PAPEIS } from "../acesso";
import { data, dataHora } from "../format";
import { Card, Chip, Estado, Vazio, useCarga, useToast } from "../ui";
import { ModalMotivo } from "./motivo";
import { Campo, ModalForm, Texto } from "./planos-form";
import "./seguranca.css";

// CD-44: quem, além do dono, entra no console e com qual papel. A API decide o alcance; aqui só se inclui, altera e remove.

type Pessoa = { id: string; nome: string; email: string; papel: string; conta_valida: boolean; duas_etapas: boolean; incluida_em: string; ultima_entrada?: string };
type Equipe = { liberada: boolean; pessoas: Pessoa[]; papeis: { papel: string; telas: string[] }[] };

// o alcance vem da API; aqui só o que cada papel grava dentro das telas dele
const INCLUI: Record<string, string> = { suporte: " Inclui registrar notas internas e contatos com os clientes.", financeiro: " Somente consulta.", leitura: " Somente consulta." };

const Opcoes = () => <>{Object.entries(PAPEIS).map(([v, nome]) => <option key={v} value={v}>{nome}</option>)}</>;

export function EquipeTela({ nomeDaTela }: { nomeDaTela: (id: string) => string | undefined }) {
  const c = useCarga(() => get<Equipe>("/plataforma/equipe"), []);
  const toast = useToast();
  const [incluir, setIncluir] = useState(false);
  const [trocar, setTrocar] = useState<Pessoa | null>(null);
  const [remover, setRemover] = useState<Pessoa | null>(null);
  const concluido = (texto: string) => { setIncluir(false); setTrocar(null); setRemover(null); toast(texto); c.recarregar(); };
  return (
    <section className="scr" aria-labelledby="h-eq">
      <div className="page-head">
        <div><div className="eyebrow">Pessoas com acesso limitado a este console</div><h1 id="h-eq">Equipe do console</h1></div>
        <div className="actions"><button className="btn primary" disabled={!c.dados} onClick={() => setIncluir(true)}>Incluir pessoa</button></div>
      </div>
      <Estado c={c} linhas={4}>{(e) => (
        <div className="grid">
          {e.liberada ? null : <p className="note s12" role="status"><Chip tom="warn">Acesso da equipe desativado</Chip> Somente o dono entra no console. A ativação é feita no servidor, pela variável NITROUS_CONSOLE_EQUIPE.</p>}
          <p className="note s12">Inclua o e-mail da pessoa no Cloudflare Access do console; o Nitrous não envia convite. A pessoa precisa ter usuário ativo no ERP, na sua empresa, com a verificação em duas etapas.</p>
          <Card classe="s7 seg-card" titulo="Pessoas da equipe" plano>
            {e.pessoas.length === 0 ? (
              <div className="card-b"><Vazio titulo="Nenhuma pessoa na equipe" texto="Somente o dono tem acesso ao console." /></div>
            ) : (
              <ul className="list">{e.pessoas.map((p) => (
                <li className="li seg-linha eq-linha" key={p.id}>
                  <div className="mid">
                    <b>{p.nome}</b>
                    <span>{p.email}</span>
                    <span>Incluída em {data(p.incluida_em)} · {p.ultima_entrada ? `último acesso em ${dataHora(p.ultima_entrada)}` : "nenhum acesso registrado"}</span>
                  </div>
                  <Chip tom="info">{PAPEIS[p.papel] ?? p.papel}</Chip>
                  {!p.conta_valida ? <Chip tom="bad">Conta sem acesso</Chip> : !p.duas_etapas ? <Chip tom="warn">Verificação em duas etapas pendente</Chip> : null}
                  <div className="seg-acoes">
                    <button className="btn sm" aria-label={`Alterar papel de ${p.nome}`} onClick={() => setTrocar(p)}>Alterar papel</button>
                    <button className="btn sm danger" aria-label={`Remover ${p.nome} da equipe`} onClick={() => setRemover(p)}>Remover</button>
                  </div>
                </li>
              ))}</ul>
            )}
          </Card>
          <Card classe="s5 seg-card" titulo="Acesso de cada papel" plano>
            <ul className="list">{e.papeis.map(({ papel, telas }) => (
              <li className="li eq-linha" key={papel}><div className="mid"><b>{PAPEIS[papel]}</b><span>{telas.map((t) => (t === "ficha" ? "ficha da empresa" : nomeDaTela(t))).filter(Boolean).join(", ")}.{INCLUI[papel]}</span></div></li>
            ))}</ul>
            <p className="hint seg-aviso">Alterações de valores, planos, situação das empresas e configurações, o acesso de suporte às contas, a segurança, a auditoria e a equipe são exclusivos do dono.</p>
          </Card>
        </div>
      )}</Estado>

      {incluir ? <Incluir fechar={() => setIncluir(false)} feito={() => concluido("Pessoa incluída na equipe")} /> : null}
      {trocar ? <Trocar p={trocar} fechar={() => setTrocar(null)} feito={() => concluido("Papel alterado")} /> : null}
      {remover ? (
        <ModalMotivo id="m-eq-remover" titulo={`Remover ${remover.nome} da equipe`} texto="O acesso ao console termina na próxima ação da pessoa. O usuário do ERP não é alterado. Remova também o e-mail dela do Cloudflare Access." botao="Remover" perigo fechar={() => setRemover(null)}
          aoConfirmar={async (motivo) => { await post(`/plataforma/equipe/${remover.id}/remover`, { motivo }); concluido("Pessoa removida da equipe"); }} />
      ) : null}
    </section>
  );
}

function Incluir({ fechar, feito }: { fechar: () => void; feito: () => void }) {
  const [email, setEmail] = useState("");
  const [papel, setPapel] = useState("suporte");
  return (
    <ModalForm id="m-eq-incluir" titulo="Incluir pessoa na equipe" botao="Incluir pessoa" fechar={fechar}
      enviar={async (motivo) => { await post("/plataforma/equipe", { email: email.trim(), papel, motivo }); feito(); }}>
      {(erros) => (
        <>
          <Texto nome="email" rotulo="E-mail do usuário no ERP" erros={erros} inteiro type="email" inputMode="email" maxLength={254} data-foco valor={email} mudar={setEmail} />
          <Campo nome="papel" rotulo="Papel" erros={erros} inteiro>
            {(p) => <select className="sel" value={papel} onChange={(e) => setPapel(e.target.value)} {...p}><Opcoes /></select>}
          </Campo>
        </>
      )}
    </ModalForm>
  );
}

function Trocar({ p: pessoa, fechar, feito }: { p: Pessoa; fechar: () => void; feito: () => void }) {
  const [papel, setPapel] = useState(pessoa.papel);
  return (
    <ModalForm id="m-eq-papel" titulo={`Alterar papel de ${pessoa.nome}`} botao="Alterar papel" pronto={papel !== pessoa.papel} fechar={fechar}
      enviar={async (motivo) => { await put(`/plataforma/equipe/${pessoa.id}`, { papel, motivo }); feito(); }}>
      {(erros) => (
        <Campo nome="papel" rotulo="Papel" erros={erros} inteiro>
          {(p) => <select className="sel" value={papel} onChange={(e) => setPapel(e.target.value)} {...p}><Opcoes /></select>}
        </Campo>
      )}
    </ModalForm>
  );
}
