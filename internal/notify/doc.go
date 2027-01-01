// Package notify finds what a person has missed without keeping a list of who
// took part in what (M2-09; architecture § Notifications).
//
// Events are public: entries of the change feed. A person's interests are
// private: their own encrypted list of signals, and the suggestions they
// wrote. Match joins the two in memory, for one person, when asked, so no
// item-to-person index exists at rest. The inbox (write-api) and the
// notifier job (cmd/job-notify) both call it. Cursors are feed positions
// (Seq) written as decimal strings.
//
// Nothing here logs or returns an account id or an item id as telemetry; the
// job reports counts only.
package notify
