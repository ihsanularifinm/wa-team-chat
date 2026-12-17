DROP TABLE IF EXISTS audit_logs;
ALTER TABLE users ALTER COLUMN role SET DEFAULT 'agent';
UPDATE users SET role = 'agent' WHERE role IN ('agent_l1', 'agent_l2', 'lead', 'manager', 'qa', 'auditor');
