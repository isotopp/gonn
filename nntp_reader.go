package main

func (s *nntpSession) readerCommand(command, _ string) (bool, error) {
	switch command {
	case "ARTICLE", "BODY", "GROUP", "HDR", "HEAD", "LAST", "LIST", "LISTGROUP",
		"NEWGROUPS", "NEWNEWS", "NEXT", "OVER", "POST", "STAT":
		if _, ok := s.service.control.readerAccess(s.readerIdentity); !ok {
			return s.authenticated(), s.reply(480, "Authentication required")
		}
	}
	return command == "TAKETHIS", s.reply(500, "Command unavailable")
}
