"use client";

import { DeskGate, Figure, PageHead } from "@/components/ui";
import { can } from "@/lib/access";
import { useDesk } from "@/lib/desk";
import { useSession } from "@/lib/session";

export default function AuditPage() {
  return (
    <DeskGate>
      <AuditBody />
    </DeskGate>
  );
}

function AuditBody() {
  const { audit, fy, mode } = useDesk();
  const { session } = useSession();
  const allow = session ? can(session.role, "audit") : false;

  if (!allow) {
    return <PageHead kicker="Audit" title="This role cannot verify the chain" lede="An accountant or auditor can open this page." />;
  }

  if (!audit) {
    return <PageHead kicker="Audit" title="The chain was not loaded" lede="Try the position page again. If it keeps failing, the verify call is refusing this session." />;
  }

  return (
    <>
      <PageHead
        kicker={mode === "ca" ? `Hash chain · ${audit.financial_year || fy}` : "Audit trail"}
        title={audit.valid ? "The chain holds" : "The chain broke"}
        lede={
          audit.valid
            ? `${audit.total_checked} records checked. Each one carries the hash of the one before it. The application role cannot rewrite this log.`
            : audit.failure_reason || "Verification failed."
        }
      />
      <section className="folio">
        <div className="folio-rule" />
        <div>
          {audit.valid ? <Figure word="Intact" /> : <Figure word="Broken" late />}
          <ul className="ruled">
            <li>
              <span>Records in this check</span>
              <b className="num">{audit.fy_records_checked}</b>
            </li>
            <li>
              <span>Chain</span>
              <b className="num">
                {audit.first_seq} → {audit.last_seq}
              </b>
            </li>
            {audit.failure_seq ? (
              <li>
                <span>Broke at</span>
                <b className="num" style={{ color: "var(--late)" }}>{audit.failure_seq}</b>
              </li>
            ) : null}
          </ul>
          <p className="whisper">
            Head hash
          </p>
          <p className="num" style={{ wordBreak: "break-all", marginTop: 6 }}>{audit.head_hash || "—"}</p>
        </div>
      </section>
    </>
  );
}
