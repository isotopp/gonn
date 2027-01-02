package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/reader"
)

// daemonAction says how the daemon carries out a control action. What else gonn has to
// know about one is in control.Action.
type daemonAction struct {
	// locked is set for an action that reads or changes what the daemon's mutex guards,
	// such as the active configuration, the peer registry, or the reader or admin
	// accounts. It runs under the mutex. One without it works on state that a subsystem
	// owns, or takes the mutex itself for a part of its work.
	locked bool
	// holdsPosts is set for an action that can change the account, catalogue,
	// moderators list, or site settings a post was authorized under. No post is filed
	// meanwhile. These are also all the actions that change the NNTP sessions' settings
	// other than the peer registry, which publishPeerRegistry publishes, and the message
	// of the day, which motdAction publishes. So the session settings are published
	// after each of them.
	holdsPosts bool
	// run returns the text of the reply as a string, or else its data, for a command
	// that supports --output json.
	run func(call) (any, error)
}

// call is a request that the daemon carries out for by, as respond has it.
type call struct {
	s   *daemon
	ctx context.Context
	by  string
	control.Request
}

// run runs req for by and puts its result in a reply.
func (s *daemon) run(ctx context.Context, by string, req control.Request) (resp control.Response, err error) {
	result, err := s.perform(ctx, by, req)
	if text, isText := result.(string); isText {
		resp.Output = text
	} else if err == nil {
		resp.Data, err = json.Marshal(result)
	}
	return resp, err
}

// handle is run for an action whose reply is a text, which another action carries out.
func (s *daemon) handle(ctx context.Context, by string, req control.Request) (string, error) {
	result, err := s.perform(ctx, by, req)
	text, _ := result.(string)
	return text, err
}

// perform runs an action with the locks that daemonActions has for it.
func (s *daemon) perform(ctx context.Context, by string, req control.Request) (any, error) {
	action, found := daemonActions[req.Action]
	if !found {
		return nil, fmt.Errorf("unknown control action %q", req.Action)
	}
	if action.holdsPosts {
		release, err := s.readerCore.HoldPosts(ctx, func() error {
			_, err := s.articles.State()
			return err
		})
		if err != nil {
			return nil, &control.Refusal{Words: "nothing was changed, because a reader's post that is being filed cannot be finished", Cause: err}
		}
		defer release()
		// Runs before the post lock is released, so posts see the change
		// whole.
		defer s.publishSessionSettings()
	}
	if action.locked {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	c := call{s, ctx, by, req}
	if values := valuesOf[req.Action]; values != nil {
		before := values(c)
		// Also after an error, since a part may have been done.
		defer func() { control.NoteChange(ctx, req.Action, before, values(c)) }()
	}
	return action.run(c)
}

// daemonActions has every control action, as control.ActionNames does.
var daemonActions map[string]daemonAction

// Some actions run others, so the table cannot be the value of its declaration.
func init() {
	daemonActions = map[string]daemonAction{
		"stats":  {run: func(c call) (any, error) { return c.s.stats(c.ctx), nil }},
		"reload": {locked: true, holdsPosts: true, run: func(c call) (any, error) { return c.s.reload() }},

		"admin.log":     {run: func(c call) (any, error) { return c.s.readJournal(c.ctx, c.Args) }},
		"admin.list":    {run: func(c call) (any, error) { return c.s.admins.Accounts().List(), nil }},
		"admin.add":     {locked: true, run: func(c call) (any, error) { return c.s.changeAdmins(c.Action, c.Args) }},
		"admin.rotate":  {locked: true, run: func(c call) (any, error) { return c.s.changeAdmins(c.Action, c.Args) }},
		"admin.access":  {locked: true, run: func(c call) (any, error) { return c.s.changeAdmins(c.Action, c.Args) }},
		"admin.enable":  {locked: true, run: func(c call) (any, error) { return c.s.changeAdmins(c.Action, c.Args) }},
		"admin.disable": {locked: true, run: func(c call) (any, error) { return c.s.changeAdmins(c.Action, c.Args) }},
		"admin.remove":  {locked: true, run: func(c call) (any, error) { return c.s.changeAdmins(c.Action, c.Args) }},

		"config.show":    {locked: true, run: func(c call) (any, error) { return c.s.showConfig() }},
		"config.sources": {run: func(c call) (any, error) { return c.s.settings(), nil }},
		"config.set":     {locked: true, holdsPosts: true, run: func(c call) (any, error) { return c.s.setConfig(c.Args) }},

		"group.list":         {run: func(c call) (any, error) { return c.s.admission.ListGroups(c.Args) }},
		"group.find":         {run: func(c call) (any, error) { return c.s.admission.FindGroups(c.Args) }},
		"group.show":         {run: func(c call) (any, error) { return c.s.showGroup(c.Args) }},
		"group.try":          {run: func(c call) (any, error) { return c.s.admission.TryPatterns(c.Args) }},
		"group.add":          {holdsPosts: true, run: func(c call) (any, error) { return c.s.admission.SetGroup(c.Args, true) }},
		"group.moderate":     {holdsPosts: true, run: func(c call) (any, error) { return c.s.admission.SetGroup(c.Args, false) }},
		"group.describe":     {holdsPosts: true, run: func(c call) (any, error) { return c.s.admission.DescribeGroup(c.Args) }},
		"group.remove":       {holdsPosts: true, run: func(c call) (any, error) { return c.s.admission.RemoveGroup(c.Args) }},
		"group.remove.plan":  {run: func(c call) (any, error) { return c.s.admission.PlanRemoval(c.Args) }},
		"group.apply":        {holdsPosts: true, run: func(c call) (any, error) { return c.s.admission.ApplyGroups(c.Args) }},
		"group.junk.plan":    {run: func(c call) (any, error) { return c.s.planJunk(c.Args) }},
		"group.junk.list":    {run: func(c call) (any, error) { return c.s.listJunk(c.Args) }},
		"group.junk.enable":  {run: func(c call) (any, error) { return c.s.enableJunk(c.ctx, c.by, c.Args) }},
		"group.junk.disable": {run: func(c call) (any, error) { return c.s.disableJunk(c.ctx, c.by, c.Args) }},
		"group.junk.add":     {locked: true, run: func(c call) (any, error) { return c.s.addJunk(c.Args) }},
		"group.junk.remove":  {locked: true, run: func(c call) (any, error) { return c.s.removeJunk(c.Args) }},
		"group.unknown.list": {run: func(c call) (any, error) { return c.s.listUnknown(c.ctx, c.Args) }},
		"group.unknown.show": {run: func(c call) (any, error) {
			group, err := oneGroup(c.Args)
			if err != nil {
				return nil, err
			}
			return c.s.admission.LookUpUnknownGroup(c.ctx, group)
		}},
		"group.unknown.like": {run: func(c call) (any, error) {
			group, err := oneGroup(c.Args)
			if err != nil {
				return nil, err
			}
			return c.s.admission.GroupsLike(c.ctx, group)
		}},
		"group.unknown.create":      {holdsPosts: true, run: func(c call) (any, error) { return c.s.admission.CreateUnknownGroups(c.ctx, c.Args) }},
		"group.unknown.create-like": {holdsPosts: true, run: func(c call) (any, error) { return c.s.admission.CreateGroupsLike(c.ctx, c.Args) }},
		"group.unknown.junk":        {locked: true, run: func(c call) (any, error) { return c.s.junkUnknown(c.Args) }},

		"controlmsg.list": {run: func(c call) (any, error) { return c.s.admission.ListControls(c.ctx, c.Args) }},
		"controlmsg.show": {run: func(c call) (any, error) { return c.s.admission.ShowControl(c.ctx, c.Args) }},
		"controlmsg.find": {run: func(c call) (any, error) { return c.s.admission.FindControl(c.ctx, c.Args) }},
		"controlmsg.checkgroups": {run: func(c call) (any, error) {
			// The script runs the binary of this daemon, by its absolute path,
			// so it does not depend on the operator's PATH.
			binary, err := os.Executable()
			if err != nil {
				binary = "gonn"
			}
			return c.s.admission.CheckgroupsScript(c.ctx, c.Args, binary)
		}},
		"controlmsg.compare":           {run: func(c call) (any, error) { return c.s.admission.CompareCheckgroups(c.ctx, c.Args) }},
		"controlmsg.apply-checkgroups": {holdsPosts: true, run: func(c call) (any, error) { return c.s.admission.ApplyCheckgroups(c.ctx, c.Args) }},
		"controlmsg.approve":           {holdsPosts: true, run: func(c call) (any, error) { return c.s.admission.ReviewControl(c.ctx, c.Args, true) }},
		"controlmsg.applied":           {run: func(c call) (any, error) { return c.s.admission.RecordAppliedCheckgroups(c.ctx, c.Args) }},
		"controlmsg.ignore":            {run: func(c call) (any, error) { return c.s.admission.ReviewControl(c.ctx, c.Args, false) }},
		"controlmsg.forget":            {run: func(c call) (any, error) { return c.s.admission.ForgetAppliedCheckgroups(c.ctx, c.Args) }},

		"controlkey.list":     {locked: true, run: func(c call) (any, error) { return c.s.controlKeys.ListAt(time.Now()), nil }},
		"controlkey.look":     {run: func(c call) (any, error) { return c.s.lookAtControlKey(c.Args) }},
		"controlkey.import":   {run: func(c call) (any, error) { return c.s.importControlKey(c.Args) }},
		"controlkey.pattern":  {locked: true, run: func(c call) (any, error) { return c.s.controlKeyAction(c.Action, c.Args) }},
		"controlkey.enable":   {locked: true, run: func(c call) (any, error) { return c.s.controlKeyAction(c.Action, c.Args) }},
		"controlkey.disable":  {locked: true, run: func(c call) (any, error) { return c.s.controlKeyAction(c.Action, c.Args) }},
		"controlkey.remove":   {locked: true, run: func(c call) (any, error) { return c.s.controlKeyAction(c.Action, c.Args) }},
		"controlkey.defaults": {locked: true, run: func(c call) (any, error) { return c.s.controlKeyAction(c.Action, c.Args) }},
		"controlkey.refresh":  {run: func(c call) (any, error) { return c.s.refreshControlKeys(c.ctx) }},

		"peer.list":        {locked: true, run: func(c call) (any, error) { return management.ListPeers(c.s.peers), nil }},
		"peer.status":      {run: func(c call) (any, error) { return c.s.peerStatus(c.Args) }},
		"peer.pause":       {locked: true, run: func(c call) (any, error) { return c.s.pausePeer(c.Args, true) }},
		"peer.resume":      {locked: true, run: func(c call) (any, error) { return c.s.pausePeer(c.Args, false) }},
		"peer.spam":        {locked: true, run: func(c call) (any, error) { return c.s.savePeer(management.PeerWithSpam(c.s.peers, c.Args)) }},
		"peer.purge":       {run: func(c call) (any, error) { return c.s.purgePeer(c.Args) }},
		"peer.remove":      {run: func(c call) (any, error) { return c.s.removePeer(c.ctx, c.Args) }},
		"peer.inbound.set": {locked: true, run: func(c call) (any, error) { return c.s.savePeer(management.InboundPeer(c.s.peers, c.Args)) }},
		"peer.inbound.remove": {locked: true, run: func(c call) (any, error) {
			return c.s.savePeer(management.PeerWithoutDirection(c.s.peers, c.Args, true))
		}},
		"peer.outbound.remove": {locked: true, run: func(c call) (any, error) {
			return c.s.savePeer(management.PeerWithoutDirection(c.s.peers, c.Args, false))
		}},
		"peer.outbound.set": {locked: true, run: func(c call) (any, error) {
			peer, err := management.OutboundPeer(c.s.peers, c.Args)
			if err == nil && c.by != control.ByCommand {
				err = management.CheckOutboundFromWeb(c.s.peers, peer, c.Args)
			}
			return c.s.savePeer(peer, err)
		}},
		"peer.legacy.inbound.set": {locked: true, run: func(c call) (any, error) { return c.s.savePeer(management.LegacyInboundPeer(c.s.peers, c.Args)) }},
		"peer.legacy.outbound.set": {locked: true, run: func(c call) (any, error) {
			return c.s.savePeer(management.LegacyOutboundPeer(c.s.peers, c.Args))
		}},
		"peer.legacy.inbound.remove": {locked: true, run: func(c call) (any, error) {
			return c.s.savePeer(management.PeerWithoutLegacyDirection(c.s.peers, c.Args, true))
		}},
		"peer.legacy.outbound.remove": {locked: true, run: func(c call) (any, error) {
			return c.s.savePeer(management.PeerWithoutLegacyDirection(c.s.peers, c.Args, false))
		}},
		"peer.user.list":            {locked: true, run: func(c call) (any, error) { return management.ListPeerUsers(c.s.peers, c.Args) }},
		"peer.user.add":             {locked: true, run: func(c call) (any, error) { return c.s.savePeer(management.PeerWithUser(c.s.peers, c.Args, true)) }},
		"peer.user.rotate":          {locked: true, run: func(c call) (any, error) { return c.s.savePeer(management.PeerWithUser(c.s.peers, c.Args, false)) }},
		"peer.user.remove":          {locked: true, run: func(c call) (any, error) { return c.s.savePeer(management.PeerWithoutUser(c.s.peers, c.Args)) }},
		"peer.subscription.show":    {locked: true, run: func(c call) (any, error) { return management.ShowSubscription(c.s.peers, c.Args) }},
		"peer.subscription.limit":   {locked: true, run: func(c call) (any, error) { return c.s.updateSubscription(c.Args, true) }},
		"peer.subscription.request": {locked: true, run: func(c call) (any, error) { return c.s.updateSubscription(c.Args, false) }},

		"spam.status":      {run: func(c call) (any, error) { return c.s.spamStatus(c.Args) }},
		"spam.list":        {run: func(c call) (any, error) { return c.s.listSpamHits(c.ctx, c.Args) }},
		"spam.show":        {run: func(c call) (any, error) { return c.s.desk.Show(c.ctx, shownID(c.Args)) }},
		"spam.test":        {run: func(c call) (any, error) { return c.s.testSpam(c.ctx, c.Args) }},
		"spam.find":        {run: func(c call) (any, error) { return c.s.findSpamHits(c.ctx, c.Args) }},
		"spam.view":        {run: func(c call) (any, error) { return c.s.desk.View(c.ctx, shownID(c.Args)) }},
		"spam.rule.list":   {run: func(c call) (any, error) { return c.s.listSpamRules(c.Args) }},
		"spam.rule.try":    {run: func(c call) (any, error) { return c.s.trySpamRule(c.ctx, c.Args) }},
		"spam.rule.check":  {run: func(c call) (any, error) { return c.s.checkSpamRule(c.ctx, c.Args) }},
		"spam.drop.plan":   {run: func(c call) (any, error) { return c.s.planSpamDrop(c.Args) }},
		"spam.settings":    {run: func(c call) (any, error) { return c.s.spamSettings(c.Args) }},
		"spam.limit":       {run: func(c call) (any, error) { return c.s.trySpamLimit(c.Args) }},
		"spam.drop":        {run: func(c call) (any, error) { return c.s.spamDrop(c.ctx, c.by, c.Args) }},
		"spam.rule.add":    {locked: true, run: func(c call) (any, error) { return c.s.changeSpamRule(c.Args, true) }},
		"spam.rule.set":    {locked: true, run: func(c call) (any, error) { return c.s.changeSpamRule(c.Args, false) }},
		"spam.rule.remove": {locked: true, run: func(c call) (any, error) { return c.s.spamRules.Remove(c.Args) }},

		"user.list": {locked: true, run: func(c call) (any, error) {
			list := c.s.readers.List()
			list.SiteLimits = &reader.SiteLimits{PostsPerHour: c.s.cfg.Reader.PostsPerHour, ModeratedPostsPerHour: c.s.cfg.Reader.ModeratedPostsPerHour}
			return list, nil
		}},
		"user.add":       {locked: true, holdsPosts: true, run: func(c call) (any, error) { return c.s.changeReaders(c.Action, c.Args) }},
		"user.rotate":    {locked: true, holdsPosts: true, run: func(c call) (any, error) { return c.s.changeReaders(c.Action, c.Args) }},
		"user.groups":    {locked: true, holdsPosts: true, run: func(c call) (any, error) { return c.s.changeReaders(c.Action, c.Args) }},
		"user.moderates": {locked: true, holdsPosts: true, run: func(c call) (any, error) { return c.s.changeReaders(c.Action, c.Args) }},
		"user.limit":     {locked: true, holdsPosts: true, run: func(c call) (any, error) { return c.s.changeReaders(c.Action, c.Args) }},
		"user.enable":    {locked: true, holdsPosts: true, run: func(c call) (any, error) { return c.s.changeReaders(c.Action, c.Args) }},
		"user.disable":   {locked: true, holdsPosts: true, run: func(c call) (any, error) { return c.s.changeReaders(c.Action, c.Args) }},
		"user.remove":    {locked: true, holdsPosts: true, run: func(c call) (any, error) { return c.s.changeReaders(c.Action, c.Args) }},

		"moderators.show":    {run: func(c call) (any, error) { return c.s.showModerators(c.Args) }},
		"moderators.address": {locked: true, run: func(c call) (any, error) { return c.s.moderatorsAction(c.Action, c.Args) }},
		"moderators.set":     {locked: true, holdsPosts: true, run: func(c call) (any, error) { return c.s.moderatorsAction(c.Action, c.Args) }},
		"moderators.clear":   {locked: true, holdsPosts: true, run: func(c call) (any, error) { return c.s.moderatorsAction(c.Action, c.Args) }},
		"motd.show":          {run: func(c call) (any, error) { return c.s.showMotd(c.Args) }},
		"motd.set":           {locked: true, run: func(c call) (any, error) { return c.s.motdAction(c.Action, c.Args) }},
		"motd.clear":         {locked: true, run: func(c call) (any, error) { return c.s.motdAction(c.Action, c.Args) }},
		"mail.check":         {run: func(c call) (any, error) { return c.s.checkMail(c.ctx, c.Args) }},

		"search.status":  {run: func(c call) (any, error) { return c.s.searchStatus(c.ctx), nil }},
		"search.rebuild": {run: func(c call) (any, error) { return c.s.rebuildHeaders() }},

		"operator.expire": {run: func(c call) (any, error) {
			if len(c.Args) != 0 {
				return "", errors.New("expire takes no arguments")
			}
			result, err := c.s.admission.Expire(c.ctx, time.Now())
			if err != nil {
				return "", expiryIncomplete(result, err)
			}
			return result.String() + "\n", nil
		}},

		"storage.check": {run: func(c call) (any, error) {
			if len(c.Args) != 0 {
				return "", errors.New("check takes no arguments")
			}
			return c.s.checkStores(c.ctx)
		}},
		"storage.sync.plan": {run: func(c call) (any, error) { return c.s.planSync(c.Args) }},
		"storage.sync": {run: func(c call) (any, error) {
			defer c.s.warnJunkOff() // It can take its buffer away.
			return c.s.syncStorage(c.ctx, c.Args)
		}},
		"storage.discard": {run: func(c call) (any, error) {
			shown, err := shownPlan(c.Args)
			if err != nil {
				return "", err
			}
			return c.s.storage.Discard(shown)
		}},
		"storage.buffer.list": {run: func(c call) (any, error) { return c.s.listBuffers(c.ctx, c.Args) }},
		"storage.buffer.add":  {run: func(c call) (any, error) { return c.s.storage.AddBuffer(c.Args) }},
		"storage.buffer.retire": {run: func(c call) (any, error) {
			defer c.s.warnJunkOff() // It can take its buffer away.
			return c.s.storage.RetireBuffer(c.ctx, c.Args)
		}},
		"storage.buffer.drain":      {run: func(c call) (any, error) { return c.s.storage.DrainBuffer(c.ctx, c.Args) }},
		"storage.buffer.remove":     {run: func(c call) (any, error) { return c.s.storage.RemoveBuffer(c.ctx, c.Args) }},
		"storage.buffer.autoremove": {run: func(c call) (any, error) { return c.s.storage.AutoRemoveBuffer(c.ctx, c.Args) }},
		"storage.buffer.cleanup":    {run: func(c call) (any, error) { return c.s.storage.CleanupBuffers(c.ctx, c.Args) }},
		"storage.metabuf.add":       {run: func(c call) (any, error) { return c.s.storage.AddMetabuf(c.Args) }},
		"storage.metabuf.remove":    {run: func(c call) (any, error) { return c.s.storage.RemoveMetabuf(c.Args) }},
		"storage.rule.list":         {run: func(c call) (any, error) { return c.s.storage.ListRules() }},
		"storage.rule.set":          {run: func(c call) (any, error) { return c.s.storage.SetRule(c.Args) }},
		"storage.rule.remove":       {run: func(c call) (any, error) { return c.s.storage.RemoveRule(c.Args) }},
	}
}

func oneGroup(args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected one group")
	}
	return args[0], nil
}
