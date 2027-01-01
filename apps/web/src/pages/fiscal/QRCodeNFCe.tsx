import { Info, Lock, QrCode, Warning } from "@phosphor-icons/react";
import type { ReactNode } from "react";
import type { Schemas } from "@nitrous/api-client";
import { Field, Select } from "../../ui/ui";

type NFCe = Schemas["FiscalConfigNFCe"];
export type AmbienteNFCe = 1 | 2;
export const ambientesQR = {
  2: { nome: "Homologação", token: "id_token_homologacao", definido: "csc_definido_homologacao", csc: "csc_homologacao" },
  1: { nome: "Produção", token: "id_token_producao", definido: "csc_definido_producao", csc: "csc_producao" },
} as const;

export function versaoQR(nfce: NFCe, ambiente: AmbienteNFCe, trava = 0) {
  return trava || (ambiente === 1 ? nfce.qr_versao_producao : nfce.qr_versao_homologacao) || 2;
}

const opcoesQR = [
  { value: "2", label: "Versão 2 · usa o CSC" },
  { value: "3", label: "Versão 3 · sem CSC" },
];

export function QRCodeNFCe({ nfce, trava, erros, onChange, credenciais }: {
  nfce: NFCe;
  trava: number;
  erros: Record<string, string>;
  onChange: (p: Partial<NFCe>) => void;
  credenciais: (ambiente: AmbienteNFCe) => ReactNode;
}) {
  const dessincronizado = !trava && versaoQR(nfce, 1) === 3 && versaoQR(nfce, 2) === 2;
  return (
    <section className="fiscal-qr" aria-labelledby="fiscal-qr-titulo">
      <header className="fiscal-qr-cabecalho">
        <span className="fiscal-qr-icone"><QrCode size={16} aria-hidden="true" /></span>
        <div>
          <h3 id="fiscal-qr-titulo">QR Code do cupom</h3>
          <p>Versão do QR Code impresso na NFC-e, selecionada por ambiente. Aplica-se à próxima nota emitida.</p>
        </div>
      </header>
      <div className="fgrid fiscal-qr-opcoes">
        {([2, 1] as const).map((ambiente) => {
          const producao = ambiente === 1;
          const campo = producao ? "qr_versao_producao" : "qr_versao_homologacao";
          const label = `QR Code em ${ambientesQR[ambiente].nome}`;
          const hint = trava ? `Fixada na versão ${trava} para todas as lojas.` : producao
            ? "Aplica-se às próximas NFC-e com valor fiscal."
            : "Notas de teste. Ambiente indicado para testar a versão 3.";
          return (
            <div key={campo} className="fiscal-qr-ambiente">
              <Field label={<>
                {label}
                {nfce.ambiente === ambiente && <small className="fiscal-qr-uso">em uso</small>}
              </>} error={erros[`nfce.${campo}`]} hint={hint}>
                <div className="fiscal-qr-controle">
                  <Select aria-label={label} value={String(versaoQR(nfce, ambiente))} options={opcoesQR} disabled={!!trava}
                    onChange={(ev) => onChange({ [campo]: Number(ev.target.value) as 2 | 3 })} />
                  {!!trava && <Lock size={16} aria-hidden="true" />}
                </div>
                {producao && dessincronizado && <small className="fiscal-rtc-aviso">
                  <Warning aria-hidden="true" /> A Homologação ainda está na versão 2. Teste a versão 3 na Homologação antes de usar em Produção.
                </small>}
              </Field>
              {credenciais(ambiente)}
            </div>
          );
        })}
      </div>
      {trava ? (
        <div className="asst-note info">
          <Lock aria-hidden="true" />
          <div><b>Versão fixada pelo suporte.</b> Todas as lojas desta instalação emitem a NFC-e com o QR Code na versão {trava}, independentemente da seleção abaixo. Removido o bloqueio, volta a valer a seleção desta tela.</div>
        </div>
      ) : null}
      {versaoQR(nfce, nfce.ambiente, trava) === 3 && (
        <div className="asst-note info">
          <Info aria-hidden="true" />
          <div><b>A versão 3 não usa o CSC.</b> Mantenha o CSC caso precise retornar à versão 2 ou conferir uma nota antiga.</div>
        </div>
      )}
      <details className="fiscal-rtc-ajuda">
        <summary><Info aria-hidden="true" /> Orientação sobre a versão</summary>
        <div className="fgrid">
          <div>
            <h4>As duas versões</h4>
            <dl>
              <dt>Versão 2 · usa o CSC</dt>
              <dd>O QR Code do cupom inclui um código calculado com o CSC da loja. Exige o ID do token e o CSC, gerados pela loja no site da SEFAZ.</dd>
              <dt>Versão 3 · sem CSC</dt>
              <dd>A versão nova da SEFAZ (NT 2025.001) tem um QR Code mais curto e dispensa o CSC. Em contingência, o cupom é assinado com o certificado digital da loja.</dd>
            </dl>
          </div>
          <div>
            <h4>Procedimento de alteração segura</h4>
            <dl>
              <dt>Primeiro em Homologação</dt>
              <dd>Altere a Homologação para a versão 3, emita um cupom de teste e leia o QR Code com o celular. Se a nota abrir no site da SEFAZ, altere também a Produção.</dd>
              <dt>Retorno à versão anterior</dt>
              <dd>Para retornar à versão 2, mantenha o CSC armazenado.</dd>
              <dt>Notas já emitidas</dt>
              <dd>A alteração aplica-se às próximas NFC-e.</dd>
            </dl>
          </div>
        </div>
      </details>
    </section>
  );
}
