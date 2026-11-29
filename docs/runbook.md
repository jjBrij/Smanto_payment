# Payments Runbook

## 1. Payment pending > 5 min
1. Look up intent by `payment_intent_id`. Find `psp_ref`.
2. Call PSP `FetchPaymentStatus(psp_ref)`.
3. Captured → run activity `psp.FinalizeSuccess` via Temporal UI. Emit captured.
4. Failed → run `psp.FinalizeFailure`.
5. Unknown → wait, do **not** mark failed. Open recon exception.

## 2. Duplicate webhook
- Expected: `psp_transactions.psp_transaction_id` UNIQUE. Duplicate returns `RowsAffected=0`, we ack 200.
- If more than one row exists → P1 bug. Freeze the webhook endpoint and escalate.

## 3. PSP outage
- `router.SetHealth("<psp>", false)`. Router will route to next healthy provider.
- Watch `outbox_events` for DLQ growth and `psp_errors_total`.
- After recovery, replay DLQ; consumer dedupe makes replay safe.

## 4. Refund stuck
- Find `psp_refund_id`. Call `FetchRefundStatus`.
- Succeeded/failed → `MarkStatus` with new state.
- Unknown after 30 min → refund workflow calls `Escalate` → status `needs_manual_review`.

## 5. Payout failed
- Inspect PSP bank file response for `utr`.
- Retry `payout.Submit` (Temporal retries automatically, max 3).
- After 3 failures → status `on_hold`. Never reissue without ops approval.

## 6. Ledger mismatch
- Query:
  ```sql
  SELECT transaction_id,
         SUM(CASE direction WHEN 'debit' THEN amount_minor ELSE -amount_minor END) AS delta
  FROM ledger_entries GROUP BY transaction_id HAVING SUM(...) <> 0;