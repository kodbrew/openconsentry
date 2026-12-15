// A sign-up screen that can't be passed until the person accepts the documents
// of the "signup" gate. The app's backend (examples/signup/server.mjs) holds
// the secret key and hands this app a short-lived client token.
import { useMemo, useState } from 'react'
import { SafeAreaView, StyleSheet, Text, TextInput, View, Pressable } from 'react-native'
import { StatusBar } from 'expo-status-bar'
import { ConsentGate, createClient, labelsEn } from '@openconsentry/react-native'

const OPENCONSENTRY_URL = process.env.EXPO_PUBLIC_OPENCONSENTRY_URL ?? 'http://localhost:8080'
const BACKEND_URL = process.env.EXPO_PUBLIC_BACKEND_URL ?? 'http://localhost:5198'

export default function App() {
  const [user, setUser] = useState('')
  const [started, setStarted] = useState(false)

  if (!started) {
    return (
      <SafeAreaView style={styles.screen}>
        <View style={styles.card}>
          <Text style={styles.title}>Create your account</Text>
          <TextInput
            testID="user"
            style={styles.input}
            placeholder="User id, e.g. user-42"
            autoCapitalize="none"
            value={user}
            onChangeText={setUser}
          />
          <Pressable
            testID="next"
            style={[styles.button, !user && styles.disabled]}
            disabled={!user}
            onPress={() => setStarted(true)}
          >
            <Text style={styles.buttonText}>Next</Text>
          </Pressable>
        </View>
        <StatusBar style="auto" />
      </SafeAreaView>
    )
  }
  return <Gate user={user} />
}

function Gate({ user }: { user: string }) {
  const client = useMemo(
    () =>
      createClient({
        baseUrl: OPENCONSENTRY_URL,
        // In a real app your backend knows who is signed in from its own session.
        token: async () => {
          const res = await fetch(`${BACKEND_URL}/api/consent-token`, {
            method: 'POST',
            headers: { 'x-demo-user': user },
          })
          if (!res.ok) throw new Error(`token request failed: ${res.status}`)
          return (await res.json()).token as string
        },
      }),
    [user],
  )
  return (
    <SafeAreaView style={styles.screen}>
      <ConsentGate client={client} gate="signup" language="en" labels={labelsEn}>
        <View style={styles.card}>
          <Text testID="welcome" style={styles.title}>
            Welcome, {user}
          </Text>
          <Text>You accepted everything this step needs.</Text>
        </View>
      </ConsentGate>
    </SafeAreaView>
  )
}

const styles = StyleSheet.create({
  screen: { flex: 1, backgroundColor: '#f4f5f7' },
  card: { margin: 16, padding: 20, gap: 12, backgroundColor: '#fff', borderRadius: 10 },
  title: { fontSize: 20, fontWeight: '600', color: '#1b2236' },
  input: { borderWidth: 1, borderColor: '#d0d4dc', borderRadius: 6, padding: 10, fontSize: 16 },
  button: { backgroundColor: '#1b2236', borderRadius: 6, padding: 12, alignItems: 'center' },
  disabled: { opacity: 0.4 },
  buttonText: { color: '#fff', fontWeight: '600' },
})
