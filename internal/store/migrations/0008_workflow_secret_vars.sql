-- Secret form fields of user tasks (task 25.3, ADR 0012): the names of the instance
-- variables they set. Their values are encrypted in workflow_instances.secrets with the
-- secret start variables.
ALTER TABLE workflow_instances ADD COLUMN secret_vars TEXT NOT NULL DEFAULT '[]';
