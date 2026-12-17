package com.kodbrew.openconsentry;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.IOException;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.atomic.AtomicInteger;
import org.junit.jupiter.api.Test;

/** The library as a Java caller sees it: blocking methods and static helpers. */
class JavaUsageTest {
    @Test
    void serverClientFromJava() throws Exception {
        try (StubServer srv = new StubServer(r -> r.getPath().endsWith("/check")
                ? new StubServer.Reply(200, OpenConsentryTestKt.GATE_REQUIRED)
                : new StubServer.Reply(201, OpenConsentryTestKt.RECEIPT))) {
            OpenConsentry.Blocking oc = new OpenConsentry(srv.getUrl(), "oc_test_x").blocking();

            GateResult res = oc.checkGate("signup", "u1", "en");
            assertFalse(Consent.isAllowed(res));

            List<DecisionInput> decisions = new ArrayList<>();
            for (ConsentDocument d : res.getPending()) {
                decisions.add(Consent.accepting(d));
            }
            Receipt rec = oc.record(new RecordInput("u1", decisions, "signup"));
            assertTrue(Consent.isAllowed(rec.getGate()));
            assertEquals(GateResult.ALLOW, rec.getGate().getDecision());
            assertEquals(DecisionInput.ACCEPT, decisions.get(0).getAction());
            assertEquals(2, srv.getRequests().size());
        }
    }

    @Test
    void errorsFailClosedFromJava() throws Exception {
        try (StubServer srv = new StubServer(r -> new StubServer.Reply(404, "{\"error\":{\"code\":\"not_found\",\"message\":\"gate not found\"}}"))) {
            OpenConsentry.Blocking oc = new OpenConsentry(srv.getUrl(), "oc_test_x", 1000L).blocking();
            GateResult res;
            try {
                res = oc.checkGate("nope", "u1");
            } catch (OpenConsentryException e) {
                assertEquals(404, e.getStatus());
                assertEquals("not_found", e.getCode());
                res = null;
            } catch (IOException e) {
                res = null;
            }
            assertFalse(Consent.isAllowed(res));
        }
    }

    @Test
    void appClientWithTokenSupplierFromJava() throws Exception {
        AtomicInteger fetched = new AtomicInteger();
        try (StubServer srv = new StubServer(r -> "Bearer oc_ct_1".equals(r.header("Authorization"))
                ? new StubServer.Reply(401, "{\"error\":{\"code\":\"unauthorized\",\"message\":\"expired\"}}")
                : new StubServer.Reply(200, OpenConsentryTestKt.GATE_ALLOW))) {
            ConsentClient.Blocking client = ConsentClient.withTokenSupplier(srv.getUrl(), () -> "oc_ct_" + fetched.incrementAndGet()).blocking();
            assertTrue(Consent.isAllowed(client.checkGate("signup")));
            assertEquals(2, fetched.get());

            ConsentClient.Blocking fixed = new ConsentClient(srv.getUrl(), "oc_ct_2").blocking();
            assertTrue(Consent.isAllowed(fixed.checkGate("signup", "tr")));
        }
    }
}
