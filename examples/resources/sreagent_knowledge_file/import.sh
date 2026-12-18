# Import an existing KnowledgeFile connector by its unique name.
# The SRE Agent does not return file content, so the first apply after import re-uploads the configured content.
terraform import sreagent_knowledge_file.architecture contoso-architecture.md
