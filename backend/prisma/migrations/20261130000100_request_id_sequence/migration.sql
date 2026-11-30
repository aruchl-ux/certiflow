-- Request numbers for REQ-NNN, replacing count(*)+1 (raced and reused numbers after deletes).
CREATE SEQUENCE IF NOT EXISTS "DocumentRequest_request_no_seq";
SELECT setval('"DocumentRequest_request_no_seq"',
  GREATEST(COALESCE((SELECT MAX(NULLIF(regexp_replace(request_id, '\D', '', 'g'), '')::bigint)
                     FROM "DocumentRequest"), 0), 1),
  (SELECT COUNT(*) > 0 FROM "DocumentRequest"));
